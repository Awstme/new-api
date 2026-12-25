package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/alipay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/thanhpk/randstr"
)

const (
	alipayTopUpTradePrefix = "ALI_"
	alipaySubTradePrefix   = "ALI_SUB_"
)

// newAlipayClient allows tests to inject a client pointing at a mock gateway.
var newAlipayClient = alipay.NewClientFromConfig

type AlipayPayRequest struct {
	Amount decimal.Decimal `json:"amount"`
}

type SubscriptionAlipayPayRequest struct {
	PlanId int `json:"plan_id"`
}

func isAlipayOfficialTopUpEnabled() bool {
	if !isPaymentComplianceConfirmed() {
		return false
	}
	return alipay.IsConfigured()
}

func isAlipayOfficialWebhookEnabled() bool {
	return isAlipayOfficialTopUpEnabled()
}

func getAlipayMinTopUp() decimal.Decimal {
	cfg := alipay.GetConfig()
	if cfg.MinTopUp > 0 {
		return decimal.NewFromFloat(cfg.MinTopUp).Round(2)
	}
	return getMinTopup()
}

func resolveAlipayNotifyURL(cfg alipay.Config) string {
	if custom := strings.TrimSpace(cfg.NotifyURL); custom != "" {
		return custom
	}
	base := strings.TrimRight(service.GetCallbackAddress(), "/")
	if base == "" {
		return ""
	}
	return base + "/api/alipay/notify"
}

func resolveAlipayReturnURL(cfg alipay.Config) string {
	if custom := strings.TrimSpace(cfg.ReturnURL); custom != "" {
		return custom
	}
	base := resolveAlipayPublicBaseURL()
	if base == "" {
		return ""
	}
	return base + "/api/alipay/return"
}

func resolveAlipayQuitURL() string {
	base := resolveAlipayPublicBaseURL()
	if base == "" {
		return ""
	}
	return base + "/wallet"
}

func resolveAlipayPublicBaseURL() string {
	base := strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(service.GetCallbackAddress()), "/")
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return ""
	}
	return base
}

func appendAlipayTopUpInfo(payMethods *[]map[string]string, data gin.H) {
	enabled := isAlipayOfficialTopUpEnabled()
	minTopUp := getAlipayMinTopUp().InexactFloat64()
	data["enable_alipay_official_topup"] = enabled
	data["alipay_official_min_topup"] = minTopUp
	if !enabled {
		return
	}

	for _, method := range *payMethods {
		if method["type"] == model.PaymentMethodAlipayOfficial {
			return
		}
	}

	displayName := strings.TrimSpace(alipay.GetConfig().DisplayName)
	if displayName == "" {
		displayName = "Alipay"
	}
	*payMethods = append(*payMethods, map[string]string{
		"name":      displayName,
		"type":      model.PaymentMethodAlipayOfficial,
		"color":     "#1677FF",
		"min_topup": strconv.FormatFloat(minTopUp, 'f', -1, 64),
	})
	data["pay_methods"] = *payMethods
}

func truncateAlipaySubject(subject string) string {
	subject = strings.TrimSpace(subject)
	const maxRunes = 80
	runes := []rune(subject)
	if len(runes) <= maxRunes {
		return subject
	}
	return string(runes[:maxRunes])
}

func RequestAlipayAmount(c *gin.Context) {
	if !isAlipayOfficialTopUpEnabled() {
		paymentError(c, common.NewMessage("Alipay configuration is incomplete"))
		return
	}

	var req AmountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}

	minTopup := getAlipayMinTopUp()
	req.Amount = req.Amount.Round(2)
	if req.Amount.LessThan(minTopup) {
		paymentError(c, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": minTopup.String()}))
		return
	}

	id := c.GetInt("id")
	if _, ok := checkedTopUpAmount(c, id, req.Amount); !ok {
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		paymentError(c, common.NewMessage("User does not exist"))
		return
	}
	payMoney := decimal.NewFromFloat(getPayMoney(req.Amount, user.Group)).Round(2)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		paymentError(c, common.NewMessage("Payment amount is too low"))
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "success", "data": payMoney.StringFixed(2)})
}

func RequestAlipayPay(c *gin.Context) {
	if !isAlipayOfficialTopUpEnabled() {
		paymentError(c, common.NewMessage("Alipay configuration is incomplete"))
		return
	}

	var req AlipayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}

	minTopup := getAlipayMinTopUp()
	req.Amount = req.Amount.Round(2)
	if req.Amount.LessThan(minTopup) {
		paymentError(c, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": minTopup.String()}))
		return
	}

	id := c.GetInt("id")
	creditedQuota, ok := checkedTopUpAmount(c, id, req.Amount)
	if !ok {
		return
	}

	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		paymentError(c, common.NewMessage("User does not exist"))
		return
	}
	payMoneyDec := decimal.NewFromFloat(getPayMoney(req.Amount, user.Group)).Round(2)
	if payMoneyDec.LessThan(decimal.NewFromFloat(0.01)) {
		paymentError(c, common.NewMessage("Payment amount is too low"))
		return
	}

	client, err := newAlipayClient()
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay client init failed error=%q", err.Error()))
		paymentError(c, common.NewMessage("Alipay configuration is incomplete"))
		return
	}

	tradeNo := fmt.Sprintf("%s%d_%d_%s", alipayTopUpTradePrefix, id, time.Now().UnixMilli(), randstr.String(6))
	topUp := &model.TopUp{
		UserId:          id,
		Amount:          getCreditAmount(req.Amount).InexactFloat64(),
		CreditQuota:     &creditedQuota,
		Money:           payMoneyDec.InexactFloat64(),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodAlipayOfficial,
		PaymentProvider: model.PaymentProviderAlipayOfficial,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay failed to create top-up order user_id=%d trade_no=%s amount=%s error=%q", id, tradeNo, req.Amount.String(), err.Error()))
		paymentError(c, common.NewMessage("Failed to create order"))
		return
	}

	cfg := alipay.GetConfig()
	payURL, err := client.BuildPayURL(alipay.PayRequest{
		OutTradeNo:  tradeNo,
		TotalAmount: payMoneyDec.StringFixed(2),
		Subject:     truncateAlipaySubject(fmt.Sprintf("%s Top-up %s", common.SystemName, req.Amount.StringFixed(2))),
		NotifyURL:   resolveAlipayNotifyURL(cfg),
		ReturnURL:   resolveAlipayReturnURL(cfg),
		QuitURL:     resolveAlipayQuitURL(),
		IsMobile:    alipay.IsMobileUserAgent(c.Request.UserAgent()),
	})
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay failed to build pay url user_id=%d trade_no=%s error=%q", id, tradeNo, err.Error()))
		topUp.Status = common.TopUpStatusFailed
		_ = topUp.Update()
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}

	logger.LogInfo(c.Request.Context(), common.LogText("Alipay top-up order created user_id=%d trade_no=%s amount=%s money=%s", id, tradeNo, req.Amount.String(), payMoneyDec.StringFixed(2)))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"pay_url":  payURL,
			"order_id": tradeNo,
		},
	})
}

func SubscriptionRequestAlipayPay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	if !isAlipayOfficialTopUpEnabled() {
		common.ApiErrorT(c, "Alipay configuration is incomplete")
		return
	}

	var req SubscriptionAlipayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	plan, err := model.GetSubscriptionPlanById(req.PlanId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !plan.Enabled {
		common.ApiErrorT(c, "Subscription plan is not enabled")
		return
	}
	priceDec := decimal.NewFromFloat(plan.PriceAmount).Round(2)
	if priceDec.LessThan(decimal.NewFromFloat(0.01)) {
		common.ApiErrorT(c, "Plan amount is too low")
		return
	}

	userId := c.GetInt("id")
	if plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(userId, plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorT(c, "Purchase limit for this plan has been reached")
			return
		}
	}

	client, err := newAlipayClient()
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay client init failed error=%q", err.Error()))
		common.ApiErrorT(c, "Alipay configuration is incomplete")
		return
	}

	tradeNo := fmt.Sprintf("%s%d_%d_%s", alipaySubTradePrefix, userId, time.Now().UnixMilli(), randstr.String(6))
	order := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           priceDec.InexactFloat64(),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodAlipayOfficial,
		PaymentProvider: model.PaymentProviderAlipayOfficial,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := order.Insert(); err != nil {
		common.ApiErrorT(c, "Failed to create order")
		return
	}

	cfg := alipay.GetConfig()
	payURL, err := client.BuildPayURL(alipay.PayRequest{
		OutTradeNo:  tradeNo,
		TotalAmount: priceDec.StringFixed(2),
		Subject:     truncateAlipaySubject(fmt.Sprintf("%s Subscription: %s", common.SystemName, plan.Title)),
		NotifyURL:   resolveAlipayNotifyURL(cfg),
		ReturnURL:   resolveAlipayReturnURL(cfg),
		QuitURL:     resolveAlipayQuitURL(),
		IsMobile:    alipay.IsMobileUserAgent(c.Request.UserAgent()),
	})
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay failed to build subscription pay url user_id=%d plan_id=%d trade_no=%s error=%q", userId, plan.Id, tradeNo, err.Error()))
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderAlipayOfficial)
		common.ApiErrorT(c, "Failed to start payment")
		return
	}

	logger.LogInfo(c.Request.Context(), common.LogText("Alipay subscription order created user_id=%d plan_id=%d trade_no=%s money=%s", userId, plan.Id, tradeNo, priceDec.StringFixed(2)))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"pay_url":  payURL,
			"order_id": tradeNo,
		},
	})
}

func AlipayNotify(c *gin.Context) {
	if !isAlipayOfficialWebhookEnabled() {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay webhook rejected reason=webhook_disabled path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		c.String(http.StatusForbidden, "failure")
		return
	}

	if err := c.Request.ParseForm(); err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay webhook failed to parse form path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		c.String(http.StatusBadRequest, "failure")
		return
	}

	client, err := newAlipayClient()
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Alipay webhook client init failed client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.String(http.StatusInternalServerError, "failure")
		return
	}

	payload, err := client.VerifyCallback(c.Request.PostForm)
	if err != nil {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay webhook verification failed client_ip=%s error=%q", c.ClientIP(), err.Error()))
		c.String(http.StatusBadRequest, "failure")
		return
	}

	logger.LogInfo(c.Request.Context(), common.LogText(
		"Alipay webhook verified out_trade_no=%s trade_no=%s trade_status=%s total_amount=%s client_ip=%s",
		payload.OutTradeNo, payload.TradeNo, payload.TradeStatus, payload.TotalAmount, c.ClientIP(),
	))

	if !alipay.IsPaidStatus(payload.TradeStatus) {
		c.String(http.StatusOK, "success")
		return
	}

	paidAmount, err := decimal.NewFromString(payload.TotalAmount)
	if err != nil || !paidAmount.IsPositive() {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay webhook invalid total_amount out_trade_no=%s total_amount=%q client_ip=%s", payload.OutTradeNo, payload.TotalAmount, c.ClientIP()))
		c.String(http.StatusOK, "success")
		return
	}

	retriable, err := settleAlipayOrder(c, payload.OutTradeNo, payload.TradeNo, paidAmount, common.GetJsonString(payload))
	if err != nil {
		if retriable {
			c.String(http.StatusInternalServerError, "failure")
			return
		}
		c.String(http.StatusOK, "success")
		return
	}

	c.String(http.StatusOK, "success")
}

// AlipayReturn handles browser redirect after payment. It verifies the return signature,
// performs a best-effort server-to-server alipay.trade.query if the order is still pending,
// and redirects back to the console.
func AlipayReturn(c *gin.Context) {
	if !isAlipayOfficialWebhookEnabled() {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}

	client, err := newAlipayClient()
	if err != nil {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}

	payload, err := client.VerifyCallback(c.Request.URL.Query())
	if err != nil || payload.OutTradeNo == "" {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay sync return verification failed client_ip=%s", c.ClientIP()))
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}

	isSub := strings.HasPrefix(payload.OutTradeNo, alipaySubTradePrefix)
	successPath := paymentReturnPath("/usage-logs")
	if isSub {
		successPath = paymentReturnPath("/wallet?pay=success")
	}

	status, exists := getAlipayOrderStatus(payload.OutTradeNo)
	if !exists {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}
	if status == common.TopUpStatusSuccess {
		c.Redirect(http.StatusFound, successPath)
		return
	}
	if status != common.TopUpStatusPending {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}

	queryRes, qErr := client.TradeQuery(c.Request.Context(), payload.OutTradeNo)
	if qErr != nil {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay return trade query failed out_trade_no=%s error=%q", payload.OutTradeNo, qErr.Error()))
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=pending"))
		return
	}
	if queryRes.Code != "10000" {
		logger.LogWarn(c.Request.Context(), common.LogText("Alipay return trade query unsuccessful out_trade_no=%s code=%s sub_code=%s", payload.OutTradeNo, queryRes.Code, queryRes.SubCode))
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=pending"))
		return
	}
	if strings.TrimSpace(queryRes.OutTradeNo) != payload.OutTradeNo {
		logger.LogError(c.Request.Context(), common.LogText("Alipay return trade query out_trade_no mismatch expected=%s actual=%s", payload.OutTradeNo, queryRes.OutTradeNo))
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=pending"))
		return
	}
	if queryRes.TradeStatus == alipay.TradeStatusClosed {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}
	if !alipay.IsPaidStatus(queryRes.TradeStatus) {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=pending"))
		return
	}

	paidAmount, pErr := decimal.NewFromString(queryRes.TotalAmount)
	if pErr != nil || !paidAmount.IsPositive() {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}
	if _, sErr := settleAlipayOrder(c, payload.OutTradeNo, strings.TrimSpace(queryRes.TradeNo), paidAmount, common.GetJsonString(queryRes)); sErr != nil {
		c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
		return
	}
	c.Redirect(http.StatusFound, successPath)
}

func getAlipayOrderStatus(tradeNo string) (status string, exists bool) {
	if strings.HasPrefix(tradeNo, alipaySubTradePrefix) {
		order := model.GetSubscriptionOrderByTradeNo(tradeNo)
		if order == nil || order.PaymentProvider != model.PaymentProviderAlipayOfficial {
			return "", false
		}
		return order.Status, true
	}
	if strings.HasPrefix(tradeNo, alipayTopUpTradePrefix) {
		topUp := model.GetTopUpByTradeNo(tradeNo)
		if topUp == nil || topUp.PaymentProvider != model.PaymentProviderAlipayOfficial {
			return "", false
		}
		return topUp.Status, true
	}
	return "", false
}

// settleAlipayOrder settles either a subscription order or a wallet top-up order.
// It returns retriable=true only for transient errors where Alipay should retry the callback.
func settleAlipayOrder(c *gin.Context, tradeNo string, alipayTradeNo string, paidAmount decimal.Decimal, rawPayload string) (retriable bool, err error) {
	if strings.HasPrefix(tradeNo, alipaySubTradePrefix) {
		LockOrder(tradeNo)
		defer UnlockOrder(tradeNo)

		order := model.GetSubscriptionOrderByTradeNo(tradeNo)
		if order == nil {
			logger.LogWarn(c.Request.Context(), common.LogText("Alipay subscription order not found trade_no=%s client_ip=%s", tradeNo, c.ClientIP()))
			return false, model.ErrSubscriptionOrderNotFound
		}
		if order.PaymentProvider != model.PaymentProviderAlipayOfficial {
			logger.LogWarn(c.Request.Context(), common.LogText("Alipay subscription provider mismatch trade_no=%s provider=%s client_ip=%s", tradeNo, order.PaymentProvider, c.ClientIP()))
			return false, model.ErrPaymentMethodMismatch
		}
		expected := decimal.NewFromFloat(order.Money).Round(2)
		if !paidAmount.Round(2).Equal(expected) {
			logger.LogError(c.Request.Context(), common.LogText("Alipay subscription amount mismatch trade_no=%s expected=%s actual=%s client_ip=%s", tradeNo, expected.StringFixed(2), paidAmount.StringFixed(2), c.ClientIP()))
			return false, model.ErrAlipayAmountMismatch
		}

		if err := model.CompleteSubscriptionOrder(tradeNo, rawPayload, model.PaymentProviderAlipayOfficial, model.PaymentMethodAlipayOfficial); err != nil {
			if errors.Is(err, model.ErrSubscriptionOrderNotFound) ||
				errors.Is(err, model.ErrPaymentMethodMismatch) ||
				errors.Is(err, model.ErrSubscriptionOrderStatusInvalid) {
				logger.LogWarn(c.Request.Context(), common.LogText("Alipay subscription order rejected trade_no=%s client_ip=%s error=%q", tradeNo, c.ClientIP(), err.Error()))
				return false, err
			}
			logger.LogError(c.Request.Context(), common.LogText("Alipay subscription completion failed trade_no=%s client_ip=%s error=%q", tradeNo, c.ClientIP(), err.Error()))
			return true, err
		}

		logger.LogInfo(c.Request.Context(), common.LogText("Alipay subscription completed trade_no=%s client_ip=%s", tradeNo, c.ClientIP()))
		return false, nil
	}

	if strings.HasPrefix(tradeNo, alipayTopUpTradePrefix) {
		LockOrder(tradeNo)
		defer UnlockOrder(tradeNo)

		alreadyDone, err := model.RechargeAlipay(tradeNo, alipayTradeNo, paidAmount, c.ClientIP())
		if err != nil {
			if errors.Is(err, model.ErrTopUpNotFound) ||
				errors.Is(err, model.ErrPaymentMethodMismatch) ||
				errors.Is(err, model.ErrTopUpStatusInvalid) ||
				errors.Is(err, model.ErrAlipayAmountMismatch) {
				logger.LogWarn(c.Request.Context(), common.LogText("Alipay top-up rejected trade_no=%s client_ip=%s error=%q", tradeNo, c.ClientIP(), err.Error()))
				return false, err
			}
			logger.LogError(c.Request.Context(), common.LogText("Alipay top-up processing failed trade_no=%s client_ip=%s error=%q", tradeNo, c.ClientIP(), err.Error()))
			return true, err
		}
		if alreadyDone {
			logger.LogInfo(c.Request.Context(), common.LogText("Alipay duplicate callback ignored trade_no=%s client_ip=%s", tradeNo, c.ClientIP()))
		} else {
			logger.LogInfo(c.Request.Context(), common.LogText("Alipay top-up succeeded trade_no=%s client_ip=%s", tradeNo, c.ClientIP()))
		}
		return false, nil
	}

	logger.LogWarn(c.Request.Context(), common.LogText("Alipay callback unrecognized trade_no prefix trade_no=%s client_ip=%s", tradeNo, c.ClientIP()))
	return false, errors.New("unrecognized alipay trade_no")
}
