package controller

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/alipay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type alipayTestRoundTripper func(*http.Request) (*http.Response, error)

func (f alipayTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type alipayTestEnv struct {
	alipayPriv *rsa.PrivateKey
	appID      string
	user       *model.User
	plan       *model.SubscriptionPlan
}

func setupAlipayControllerTest(t *testing.T) *alipayTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.Log{}, &model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}))

	oldDB := model.DB
	oldLogDB := model.LOG_DB
	oldRedisEnabled := common.RedisEnabled
	oldQuotaPerUnit := common.QuotaPerUnit
	oldPrice := operation_setting.Price
	oldMinTopUp := operation_setting.MinTopUp
	oldServerAddress := system_setting.ServerAddress
	oldComplianceConfirmed := operation_setting.GetPaymentSetting().ComplianceConfirmed
	oldComplianceVersion := operation_setting.GetPaymentSetting().ComplianceTermsVersion
	oldNewClient := newAlipayClient

	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	common.QuotaPerUnit = 500000
	operation_setting.Price = 7
	operation_setting.MinTopUp = 1
	system_setting.ServerAddress = "https://pay.example.com"
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion

	appPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	alipayPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	privBytes, err := x509.MarshalPKCS8PrivateKey(appPriv)
	require.NoError(t, err)
	pubBytes, err := x509.MarshalPKIXPublicKey(&alipayPriv.PublicKey)
	require.NoError(t, err)

	const appID = "2021000123456789"
	restoreAlipayCfg := alipay.SetConfigForTest(alipay.Config{
		Enabled:         true,
		AppID:           appID,
		PrivateKey:      base64.StdEncoding.EncodeToString(privBytes),
		AlipayPublicKey: base64.StdEncoding.EncodeToString(pubBytes),
		DisplayName:     "Alipay",
	})

	t.Cleanup(func() {
		restoreAlipayCfg()
		newAlipayClient = oldNewClient
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		common.RedisEnabled = oldRedisEnabled
		common.QuotaPerUnit = oldQuotaPerUnit
		operation_setting.Price = oldPrice
		operation_setting.MinTopUp = oldMinTopUp
		system_setting.ServerAddress = oldServerAddress
		operation_setting.GetPaymentSetting().ComplianceConfirmed = oldComplianceConfirmed
		operation_setting.GetPaymentSetting().ComplianceTermsVersion = oldComplianceVersion
	})

	user := &model.User{
		Id:       42,
		Username: "alipay_user",
		Group:    "default",
		Status:   common.UserStatusEnabled,
		Quota:    0,
	}
	require.NoError(t, db.Create(user).Error)

	plan := &model.SubscriptionPlan{
		Id:            7,
		Title:         "Pro Monthly",
		PriceAmount:   28,
		Currency:      "CNY",
		DurationUnit:  model.SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
		TotalAmount:   2_000_000,
	}
	require.NoError(t, db.Create(plan).Error)

	return &alipayTestEnv{
		alipayPriv: alipayPriv,
		appID:      appID,
		user:       user,
		plan:       plan,
	}
}

func (e *alipayTestEnv) signCallback(t *testing.T, vals url.Values) url.Values {
	t.Helper()
	vals.Set("app_id", e.appID)
	vals.Set("sign_type", "RSA2")
	vals.Del("sign")

	keys := make([]string, 0, len(vals))
	for k := range vals {
		if k == "sign" || k == "sign_type" || vals.Get(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(vals.Get(k))
	}
	digest := sha256.Sum256([]byte(b.String()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, e.alipayPriv, crypto.SHA256, digest[:])
	require.NoError(t, err)
	vals.Set("sign", base64.StdEncoding.EncodeToString(sig))
	return vals
}

func TestAlipayTopUpFlowAndNotifySecurity(t *testing.T) {
	env := setupAlipayControllerTest(t)

	// 1. GetTopUpInfo advertises alipay_official when enabled & compliance confirmed.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/info", nil)
	GetTopUpInfo(c)
	require.Equal(t, http.StatusOK, w.Code)
	var infoResp struct {
		Data struct {
			EnableAlipayOfficialTopup bool                `json:"enable_alipay_official_topup"`
			PayMethods                []map[string]string `json:"pay_methods"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &infoResp))
	assert.True(t, infoResp.Data.EnableAlipayOfficialTopup)
	assert.True(t, slices.ContainsFunc(infoResp.Data.PayMethods, func(m map[string]string) bool {
		return m["type"] == model.PaymentMethodAlipayOfficial
	}))

	// 2. RequestAlipayPay creates order & selects wap.pay on mobile UA.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Set("id", env.user.Id)
	req := httptest.NewRequest(http.MethodPost, "/api/user/alipay/pay", strings.NewReader(`{"amount":14}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148")
	c.Request = req
	RequestAlipayPay(c)
	require.Equal(t, http.StatusOK, w.Code)

	var payResp struct {
		Message string `json:"message"`
		Data    struct {
			PayURL  string `json:"pay_url"`
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payResp))
	require.Equal(t, "success", payResp.Message)
	require.True(t, strings.HasPrefix(payResp.Data.OrderID, alipayTopUpTradePrefix))
	parsedPayURL, err := url.Parse(payResp.Data.PayURL)
	require.NoError(t, err)
	assert.Equal(t, alipay.MethodWapPay, parsedPayURL.Query().Get("method"))

	// 3. Rejects mismatched total_amount without crediting quota.
	mismatchVals := env.signCallback(t, url.Values{
		"out_trade_no": {payResp.Data.OrderID},
		"trade_no":     {"2026122500001"},
		"trade_status": {alipay.TradeStatusSuccess},
		"total_amount": {"1.00"},
	})
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	req = httptest.NewRequest(http.MethodPost, "/api/alipay/notify", strings.NewReader(mismatchVals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Request = req
	AlipayNotify(c)
	assert.Equal(t, http.StatusOK, w.Code)
	var reloadedUser model.User
	require.NoError(t, model.DB.First(&reloadedUser, env.user.Id).Error)
	assert.Equal(t, 0, reloadedUser.Quota)

	// 4. Valid RSA2 notify credits quota exactly once (14 CNY / 7 price = 2 USD = 1,000,000 quota).
	validVals := env.signCallback(t, url.Values{
		"out_trade_no": {payResp.Data.OrderID},
		"trade_no":     {"2026122500002"},
		"trade_status": {alipay.TradeStatusSuccess},
		"total_amount": {"14.00"},
	})
	for range 2 {
		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)
		req = httptest.NewRequest(http.MethodPost, "/api/alipay/notify", strings.NewReader(validVals.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Request = req
		AlipayNotify(c)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "success", w.Body.String())
	}

	require.NoError(t, model.DB.First(&reloadedUser, env.user.Id).Error)
	assert.Equal(t, 1_000_000, reloadedUser.Quota)

	order := model.GetTopUpByTradeNo(payResp.Data.OrderID)
	require.NotNil(t, order)
	assert.Equal(t, common.TopUpStatusSuccess, order.Status)

	// Verify Alipay platform trade_no is recorded in the persisted top-up log.
	var topupLog model.Log
	require.NoError(t, model.DB.Where("user_id = ? AND type = ?", env.user.Id, model.LogTypeTopup).Order("id desc").First(&topupLog).Error)
	assert.Contains(t, topupLog.Content, "2026122500002")
}

func TestAlipaySubscriptionFlowAndReturnQueryFallback(t *testing.T) {
	env := setupAlipayControllerTest(t)

	// 1. Create Alipay subscription order on desktop UA -> alipay.trade.page.pay.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", env.user.Id)
	req := httptest.NewRequest(http.MethodPost, "/api/subscription/alipay/pay", strings.NewReader(`{"plan_id":7}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/125.0")
	c.Request = req
	SubscriptionRequestAlipayPay(c)
	require.Equal(t, http.StatusOK, w.Code)

	var payResp struct {
		Message string `json:"message"`
		Data    struct {
			PayURL  string `json:"pay_url"`
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payResp))
	require.Equal(t, "success", payResp.Message)
	require.True(t, strings.HasPrefix(payResp.Data.OrderID, alipaySubTradePrefix))
	parsedPayURL, err := url.Parse(payResp.Data.PayURL)
	require.NoError(t, err)
	assert.Equal(t, alipay.MethodPagePay, parsedPayURL.Query().Get("method"))

	// 2. Mock alipay.trade.query transport to verify sync return statuses and out_trade_no guard.
	var queryCalls int
	var nextQueryNode string
	newAlipayClient = func() (*alipay.Client, error) {
		client, err := alipay.NewClientFromConfig()
		if err != nil {
			return nil, err
		}
		client.SetHTTPClient(&http.Client{
			Transport: alipayTestRoundTripper(func(*http.Request) (*http.Response, error) {
				queryCalls++
				digest := sha256.Sum256([]byte(nextQueryNode))
				sigBytes, signErr := rsa.SignPKCS1v15(rand.Reader, env.alipayPriv, crypto.SHA256, digest[:])
				require.NoError(t, signErr)
				respBody := `{"alipay_trade_query_response":` + nextQueryNode + `,"sign":"` + base64.StdEncoding.EncodeToString(sigBytes) + `"}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(respBody)),
				}, nil
			}),
		})
		return client, nil
	}

	returnVals := env.signCallback(t, url.Values{
		"out_trade_no": {payResp.Data.OrderID},
		"trade_no":     {"2026122500009"},
		"total_amount": {"28.00"},
	})

	// 2a. WAIT_BUYER_PAY must redirect to pending, not success.
	nextQueryNode = `{"code":"10000","msg":"Success","out_trade_no":"` + payResp.Data.OrderID + `","trade_no":"2026122500009","trade_status":"WAIT_BUYER_PAY","total_amount":"28.00"}`
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/alipay/return?"+returnVals.Encode(), nil)
	AlipayReturn(c)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://pay.example.com/wallet?pay=pending", w.Header().Get("Location"))

	// 2b. Mismatched out_trade_no in query response must NOT settle the order.
	nextQueryNode = `{"code":"10000","msg":"Success","out_trade_no":"ALI_SUB_OTHER","trade_no":"2026122500009","trade_status":"TRADE_SUCCESS","total_amount":"28.00"}`
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/alipay/return?"+returnVals.Encode(), nil)
	AlipayReturn(c)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://pay.example.com/wallet?pay=pending", w.Header().Get("Location"))

	// 2c. TRADE_CLOSED must redirect to fail.
	nextQueryNode = `{"code":"10000","msg":"Success","out_trade_no":"` + payResp.Data.OrderID + `","trade_no":"2026122500009","trade_status":"TRADE_CLOSED","total_amount":"28.00"}`
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/alipay/return?"+returnVals.Encode(), nil)
	AlipayReturn(c)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://pay.example.com/wallet?pay=fail", w.Header().Get("Location"))

	// 2d. TRADE_SUCCESS with matching out_trade_no settles and redirects to success.
	nextQueryNode = `{"code":"10000","msg":"Success","out_trade_no":"` + payResp.Data.OrderID + `","trade_no":"2026122500009","trade_status":"TRADE_SUCCESS","total_amount":"28.00"}`
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/alipay/return?"+returnVals.Encode(), nil)
	AlipayReturn(c)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://pay.example.com/wallet?pay=success", w.Header().Get("Location"))

	var subCount int64
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("user_id = ? AND plan_id = ?", env.user.Id, env.plan.Id).Count(&subCount).Error)
	assert.Equal(t, int64(1), subCount)

	// 2e. Repeated sync return on already-completed order succeeds without calling TradeQuery again.
	callsBefore := queryCalls
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/alipay/return?"+returnVals.Encode(), nil)
	AlipayReturn(c)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://pay.example.com/wallet?pay=success", w.Header().Get("Location"))
	assert.Equal(t, callsBefore, queryCalls)
}

func TestAlipayResolveQuitURL_NeverReturnsRelativePath(t *testing.T) {
	oldServer := system_setting.ServerAddress
	oldCallback := operation_setting.CustomCallbackAddress
	t.Cleanup(func() {
		system_setting.ServerAddress = oldServer
		operation_setting.CustomCallbackAddress = oldCallback
	})

	system_setting.ServerAddress = ""
	operation_setting.CustomCallbackAddress = "https://cb.example.com/"
	assert.Equal(t, "https://cb.example.com/wallet", resolveAlipayQuitURL())

	operation_setting.CustomCallbackAddress = ""
	assert.Equal(t, "", resolveAlipayQuitURL())
}
