package alipay

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type testKeyPair struct {
	appPriv      *rsa.PrivateKey
	alipayPriv   *rsa.PrivateKey
	appPrivPKCS8 string
	appPrivPKCS1 string
	alipayPubRaw string
	alipayPubPEM string
	appPrivPEM   string
}

func generateTestKeyPair(t *testing.T) testKeyPair {
	t.Helper()
	appPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	alipayPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(appPriv)
	require.NoError(t, err)
	pkcs1Bytes := x509.MarshalPKCS1PrivateKey(appPriv)
	pubBytes, err := x509.MarshalPKIXPublicKey(&alipayPriv.PublicKey)
	require.NoError(t, err)

	appPrivPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes}))
	alipayPubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes}))

	return testKeyPair{
		appPriv:      appPriv,
		alipayPriv:   alipayPriv,
		appPrivPKCS8: base64.StdEncoding.EncodeToString(pkcs8Bytes),
		appPrivPKCS1: base64.StdEncoding.EncodeToString(pkcs1Bytes),
		alipayPubRaw: base64.StdEncoding.EncodeToString(pubBytes),
		alipayPubPEM: alipayPubPEM,
		appPrivPEM:   appPrivPEM,
	}
}

func signAsAlipay(t *testing.T, priv *rsa.PrivateKey, content string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(content))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

func TestParseKeys_SupportsRawAndPEMFormats(t *testing.T) {
	kp := generateTestKeyPair(t)

	for _, raw := range []string{kp.appPrivPKCS8, kp.appPrivPKCS1, kp.appPrivPEM} {
		parsed, err := ParsePrivateKey(raw)
		require.NoError(t, err)
		assert.Equal(t, kp.appPriv.N, parsed.N)
	}

	for _, raw := range []string{kp.alipayPubRaw, kp.alipayPubPEM} {
		parsed, err := ParsePublicKey(raw)
		require.NoError(t, err)
		assert.Equal(t, kp.alipayPriv.PublicKey.N, parsed.N)
	}

	_, err := ParsePrivateKey("not-a-valid-key")
	require.Error(t, err)
	_, err = ParsePublicKey("not-a-valid-key")
	require.Error(t, err)
}

func TestBuildPayURL_DesktopAndMobileRSA2Signature(t *testing.T) {
	kp := generateTestKeyPair(t)
	client, err := NewClient(Config{
		Enabled:         true,
		AppID:           "2021000123456789",
		PrivateKey:      kp.appPrivPKCS8,
		AlipayPublicKey: kp.alipayPubRaw,
		Sandbox:         true,
	})
	require.NoError(t, err)

	testCases := []struct {
		name            string
		isMobile        bool
		wantMethod      string
		wantProductCode string
	}{
		{name: "desktop uses page pay", isMobile: false, wantMethod: MethodPagePay, wantProductCode: ProductCodePagePay},
		{name: "mobile uses wap pay", isMobile: true, wantMethod: MethodWapPay, wantProductCode: ProductCodeWapPay},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rawURL, err := client.BuildPayURL(PayRequest{
				OutTradeNo:  "ALI_1_1700000000_abcdef",
				TotalAmount: "19.90",
				Subject:     "Test Top-up",
				NotifyURL:   "https://example.com/api/alipay/notify",
				ReturnURL:   "https://example.com/api/alipay/return",
				QuitURL:     "https://example.com/wallet",
				IsMobile:    tc.isMobile,
			})
			require.NoError(t, err)

			parsed, err := url.Parse(rawURL)
			require.NoError(t, err)
			assert.Equal(t, "openapi-sandbox.dl.alipaydev.com", parsed.Host)

			q := parsed.Query()
			assert.Equal(t, tc.wantMethod, q.Get("method"))
			assert.Equal(t, "2021000123456789", q.Get("app_id"))
			assert.Equal(t, "RSA2", q.Get("sign_type"))
			assert.Contains(t, q.Get("biz_content"), tc.wantProductCode)

			// Verify outbound request signature using app's public key (includes sign_type)
			signContent := buildSignContent(q, false)
			require.NoError(t, verifyRSA2(&kp.appPriv.PublicKey, signContent, q.Get("sign")))
		})
	}
}

func TestVerifyCallback_ValidAndRejectionCases(t *testing.T) {
	kp := generateTestKeyPair(t)
	client, err := NewClient(Config{
		Enabled:         true,
		AppID:           "2021000123456789",
		PrivateKey:      kp.appPrivPKCS8,
		AlipayPublicKey: kp.alipayPubRaw,
	})
	require.NoError(t, err)

	makeSignedValues := func(overrides map[string]string) url.Values {
		vals := url.Values{
			"app_id":       {"2021000123456789"},
			"out_trade_no": {"ALI_1_1700000000_abcdef"},
			"trade_no":     {"2026122522001400010500001234"},
			"trade_status": {TradeStatusSuccess},
			"total_amount": {"100.00"},
			"sign_type":    {"RSA2"},
		}
		for k, v := range overrides {
			if v == "" {
				vals.Del(k)
			} else {
				vals.Set(k, v)
			}
		}
		signContent := buildSignContent(vals, true)
		vals.Set("sign", signAsAlipay(t, kp.alipayPriv, signContent))
		return vals
	}

	t.Run("valid RSA2 callback passes", func(t *testing.T) {
		vals := makeSignedValues(nil)
		payload, err := client.VerifyCallback(vals)
		require.NoError(t, err)
		assert.Equal(t, "ALI_1_1700000000_abcdef", payload.OutTradeNo)
		assert.Equal(t, "100.00", payload.TotalAmount)
		assert.Equal(t, TradeStatusSuccess, payload.TradeStatus)
	})

	t.Run("tampered total_amount is rejected", func(t *testing.T) {
		vals := makeSignedValues(nil)
		vals.Set("total_amount", "0.01")
		_, err := client.VerifyCallback(vals)
		require.ErrorIs(t, err, ErrInvalidSignature)
	})

	t.Run("wrong sign_type downgrade is rejected", func(t *testing.T) {
		vals := makeSignedValues(map[string]string{"sign_type": "RSA"})
		_, err := client.VerifyCallback(vals)
		require.ErrorIs(t, err, ErrInvalidSignType)
	})

	t.Run("mismatched app_id is rejected", func(t *testing.T) {
		vals := makeSignedValues(map[string]string{"app_id": "2021999999999999"})
		_, err := client.VerifyCallback(vals)
		require.ErrorIs(t, err, ErrAppIDMismatch)
	})

	t.Run("missing signature is rejected", func(t *testing.T) {
		vals := makeSignedValues(nil)
		vals.Del("sign")
		_, err := client.VerifyCallback(vals)
		require.ErrorIs(t, err, ErrMissingSignature)
	})
}

func TestTradeQuery_VerifiesSignedGatewayResponse(t *testing.T) {
	kp := generateTestKeyPair(t)
	client, err := NewClient(Config{
		Enabled:         true,
		AppID:           "2021000123456789",
		PrivateKey:      kp.appPrivPKCS8,
		AlipayPublicKey: kp.alipayPubRaw,
	})
	require.NoError(t, err)

	node := `{"code":"10000","msg":"Success","out_trade_no":"ALI_1_order","trade_no":"202612250001","trade_status":"TRADE_SUCCESS","total_amount":"50.00"}`
	validSig := signAsAlipay(t, kp.alipayPriv, node)

	tamper := false
	client.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rawBody, readErr := io.ReadAll(r.Body)
			require.NoError(t, readErr)
			form, parseErr := url.ParseQuery(string(rawBody))
			require.NoError(t, parseErr)
			assert.Equal(t, MethodTradeQuery, form.Get("method"))

			respNode := node
			if tamper {
				respNode = `{"code":"10000","msg":"Success","out_trade_no":"ALI_1_order","trade_no":"202612250001","trade_status":"TRADE_SUCCESS","total_amount":"0.01"}`
			}
			body := `{"alipay_trade_query_response":` + respNode + `,"sign":"` + validSig + `"}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	})

	res, err := client.TradeQuery(context.Background(), "ALI_1_order")
	require.NoError(t, err)
	assert.Equal(t, "10000", res.Code)
	assert.Equal(t, TradeStatusSuccess, res.TradeStatus)
	assert.Equal(t, "50.00", res.TotalAmount)

	tamper = true
	_, err = client.TradeQuery(context.Background(), "ALI_1_order")
	require.ErrorIs(t, err, ErrInvalidSignature)
}

func TestIsMobileUserAgent(t *testing.T) {
	assert.True(t, IsMobileUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148"))
	assert.True(t, IsMobileUserAgent("Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36"))
	assert.False(t, IsMobileUserAgent("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/125.0.0.0 Safari/537.36"))
	assert.False(t, IsMobileUserAgent(""))
}

func TestValidateOption(t *testing.T) {
	kp := generateTestKeyPair(t)
	restore := SetConfigForTest(Config{})
	t.Cleanup(restore)

	assert.NoError(t, ValidateOption(OptionKeyPrivateKey, kp.appPrivPKCS8))
	assert.NoError(t, ValidateOption(OptionKeyAlipayPublicKey, kp.alipayPubRaw))
	assert.NoError(t, ValidateOption(OptionKeyNotifyURL, "https://api.example.com/api/alipay/notify"))
	assert.NoError(t, ValidateOption(OptionKeyMinTopUp, "10"))
	assert.Error(t, ValidateOption(OptionKeyEnabled, "true"))
	assert.Error(t, ValidateOption(OptionKeyPrivateKey, "bad-key"))
	assert.Error(t, ValidateOption(OptionKeyAlipayPublicKey, "bad-key"))
	assert.Error(t, ValidateOption(OptionKeyNotifyURL, "ftp://example.com"))
	assert.Error(t, ValidateOption(OptionKeyMinTopUp, "-5"))

	SetConfigForTest(Config{
		AppID:           "2021000123456789",
		PrivateKey:      kp.appPrivPKCS8,
		AlipayPublicKey: kp.alipayPubRaw,
	})
	assert.NoError(t, ValidateOption(OptionKeyEnabled, "true"))
}

func TestExtractJSONObjectRaw_IgnoresStringAndNestedMatches(t *testing.T) {
	raw := []byte(`{"debug":"\"alipay_trade_query_response\":{\"code\":\"99999\"}","nested":{"alipay_trade_query_response":{"code":"88888"}},"alipay_trade_query_response":{"code":"10000","msg":"Success"},"sign":"abc"}`)
	got, err := extractJSONObjectRaw(raw, "alipay_trade_query_response")
	require.NoError(t, err)
	assert.Equal(t, `{"code":"10000","msg":"Success"}`, got)
}
