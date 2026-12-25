package alipay

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	ProductionGatewayURL = "https://openapi.alipay.com/gateway.do"
	SandboxGatewayURL    = "https://openapi-sandbox.dl.alipaydev.com/gateway.do"

	MethodPagePay    = "alipay.trade.page.pay"
	MethodWapPay     = "alipay.trade.wap.pay"
	MethodTradeQuery = "alipay.trade.query"

	ProductCodePagePay = "FAST_INSTANT_TRADE_PAY"
	ProductCodeWapPay  = "QUICK_WAP_WAY"

	TradeStatusSuccess  = "TRADE_SUCCESS"
	TradeStatusFinished = "TRADE_FINISHED"
	TradeStatusWaitPay  = "WAIT_BUYER_PAY"
	TradeStatusClosed   = "TRADE_CLOSED"

	signTypeRSA2 = "RSA2"
)

var (
	ErrConfigIncomplete   = errors.New("alipay configuration is incomplete")
	ErrInvalidSignType    = errors.New("alipay callback sign_type must be RSA2")
	ErrMissingSignature   = errors.New("alipay signature is missing")
	ErrInvalidSignature   = errors.New("alipay signature verification failed")
	ErrAppIDMismatch      = errors.New("alipay app_id mismatch")
	ErrGatewayRequestFail = errors.New("alipay gateway request failed")
)

var beijingZone = time.FixedZone("CST", 8*3600)

// Client implements Alipay OpenAPI RSA2 signing, callback verification, and order query
// using only the Go standard library.
type Client struct {
	appID      string
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	gatewayURL string
	httpClient *http.Client
	nowFunc    func() time.Time
}

// PayRequest describes the parameters for creating a web or mobile web payment URL.
type PayRequest struct {
	OutTradeNo  string
	TotalAmount string
	Subject     string
	NotifyURL   string
	ReturnURL   string
	QuitURL     string
	IsMobile    bool
}

// CallbackPayload holds verified fields from Alipay's async notify or sync return.
type CallbackPayload struct {
	AppID       string
	OutTradeNo  string
	TradeNo     string
	TradeStatus string
	TotalAmount string
	SellerID    string
	BuyerID     string
}

// TradeQueryResult holds verified fields from alipay.trade.query.
type TradeQueryResult struct {
	Code        string `json:"code"`
	Msg         string `json:"msg"`
	SubCode     string `json:"sub_code"`
	SubMsg      string `json:"sub_msg"`
	OutTradeNo  string `json:"out_trade_no"`
	TradeNo     string `json:"trade_no"`
	TradeStatus string `json:"trade_status"`
	TotalAmount string `json:"total_amount"`
}

// NewClientFromConfig creates a Client using the currently active Alipay Config.
func NewClientFromConfig() (*Client, error) {
	return NewClient(GetConfig())
}

// NewClient validates cfg and builds a ready-to-use Alipay RSA2 Client.
func NewClient(cfg Config) (*Client, error) {
	appID := strings.TrimSpace(cfg.AppID)
	if appID == "" || strings.TrimSpace(cfg.PrivateKey) == "" || strings.TrimSpace(cfg.AlipayPublicKey) == "" {
		return nil, ErrConfigIncomplete
	}
	privKey, err := ParsePrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("parse alipay private key: %w", err)
	}
	pubKey, err := ParsePublicKey(cfg.AlipayPublicKey)
	if err != nil {
		return nil, fmt.Errorf("parse alipay public key: %w", err)
	}
	gatewayURL := ProductionGatewayURL
	if cfg.Sandbox {
		gatewayURL = SandboxGatewayURL
	}
	return &Client{
		appID:      appID,
		privateKey: privKey,
		publicKey:  pubKey,
		gatewayURL: gatewayURL,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		nowFunc:    time.Now,
	}, nil
}

// SetGatewayURL overrides the Alipay gateway URL (useful for testing).
func (c *Client) SetGatewayURL(rawURL string) {
	if strings.TrimSpace(rawURL) != "" {
		c.gatewayURL = strings.TrimSpace(rawURL)
	}
}

// SetHTTPClient overrides the underlying HTTP client (useful for testing).
func (c *Client) SetHTTPClient(client *http.Client) {
	if client != nil {
		c.httpClient = client
	}
}

// BuildPayURL constructs a signed Alipay redirect URL for PC web (alipay.trade.page.pay)
// or mobile web (alipay.trade.wap.pay).
func (c *Client) BuildPayURL(req PayRequest) (string, error) {
	if strings.TrimSpace(req.OutTradeNo) == "" || strings.TrimSpace(req.TotalAmount) == "" || strings.TrimSpace(req.Subject) == "" {
		return "", errors.New("alipay pay request missing required fields")
	}

	method := MethodPagePay
	bizContentMap := map[string]any{
		"out_trade_no": req.OutTradeNo,
		"total_amount": req.TotalAmount,
		"subject":      req.Subject,
		"product_code": ProductCodePagePay,
	}
	if req.IsMobile {
		method = MethodWapPay
		bizContentMap["product_code"] = ProductCodeWapPay
		if strings.TrimSpace(req.QuitURL) != "" {
			bizContentMap["quit_url"] = strings.TrimSpace(req.QuitURL)
		}
	}

	bizBytes, err := common.Marshal(bizContentMap)
	if err != nil {
		return "", fmt.Errorf("marshal alipay biz_content: %w", err)
	}

	params := c.buildCommonParams(method, string(bizBytes))
	if strings.TrimSpace(req.NotifyURL) != "" {
		params.Set("notify_url", strings.TrimSpace(req.NotifyURL))
	}
	if strings.TrimSpace(req.ReturnURL) != "" {
		params.Set("return_url", strings.TrimSpace(req.ReturnURL))
	}

	if err := c.signRequestParams(params); err != nil {
		return "", err
	}

	return c.gatewayURL + "?" + params.Encode(), nil
}

// VerifyCallback validates an Alipay async notify (POST form) or sync return (GET query).
// Both sign and sign_type are excluded from the RSA2 verification payload per Alipay spec.
func (c *Client) VerifyCallback(values url.Values) (*CallbackPayload, error) {
	if len(values) == 0 {
		return nil, ErrMissingSignature
	}
	sign := strings.TrimSpace(values.Get("sign"))
	if sign == "" {
		return nil, ErrMissingSignature
	}
	signType := strings.TrimSpace(values.Get("sign_type"))
	if !strings.EqualFold(signType, signTypeRSA2) {
		return nil, ErrInvalidSignType
	}

	signContent := buildSignContent(values, true)
	if err := verifyRSA2(c.publicKey, signContent, sign); err != nil {
		return nil, err
	}

	appID := strings.TrimSpace(values.Get("app_id"))
	if appID != c.appID {
		return nil, ErrAppIDMismatch
	}

	return &CallbackPayload{
		AppID:       appID,
		OutTradeNo:  strings.TrimSpace(values.Get("out_trade_no")),
		TradeNo:     strings.TrimSpace(values.Get("trade_no")),
		TradeStatus: strings.TrimSpace(values.Get("trade_status")),
		TotalAmount: strings.TrimSpace(values.Get("total_amount")),
		SellerID:    strings.TrimSpace(values.Get("seller_id")),
		BuyerID:     strings.TrimSpace(values.Get("buyer_id")),
	}, nil
}

// TradeQuery calls alipay.trade.query and verifies the gateway's RSA2 response signature.
func (c *Client) TradeQuery(ctx context.Context, outTradeNo string) (*TradeQueryResult, error) {
	if strings.TrimSpace(outTradeNo) == "" {
		return nil, errors.New("out_trade_no is required")
	}
	bizBytes, err := common.Marshal(map[string]string{
		"out_trade_no": strings.TrimSpace(outTradeNo),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal trade query biz_content: %w", err)
	}

	params := c.buildCommonParams(MethodTradeQuery, string(bizBytes))
	if err := c.signRequestParams(params); err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.gatewayURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGatewayRequestFail, err)
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGatewayRequestFail, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrGatewayRequestFail, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: status=%d", ErrGatewayRequestFail, resp.StatusCode)
	}

	const respKey = "alipay_trade_query_response"
	rawNode, err := extractJSONObjectRaw(body, respKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGatewayRequestFail, err)
	}

	var envelope struct {
		Sign string `json:"sign"`
	}
	if err := common.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: decode sign: %v", ErrGatewayRequestFail, err)
	}
	if strings.TrimSpace(envelope.Sign) == "" {
		return nil, ErrMissingSignature
	}
	if err := verifyRSA2(c.publicKey, rawNode, envelope.Sign); err != nil {
		return nil, err
	}

	var result TradeQueryResult
	if err := common.Unmarshal([]byte(rawNode), &result); err != nil {
		return nil, fmt.Errorf("%w: decode response: %v", ErrGatewayRequestFail, err)
	}
	return &result, nil
}

// IsPaidStatus returns true when tradeStatus represents a completed Alipay payment.
func IsPaidStatus(tradeStatus string) bool {
	return tradeStatus == TradeStatusSuccess || tradeStatus == TradeStatusFinished
}

// IsMobileUserAgent detects mobile browsers to choose alipay.trade.wap.pay over page.pay.
func IsMobileUserAgent(userAgent string) bool {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	if ua == "" {
		return false
	}
	for _, token := range []string{
		"mobile",
		"android",
		"iphone",
		"ipad",
		"ipod",
		"windows phone",
		"harmonyos",
		"micromessenger",
		"alipayclient",
	} {
		if strings.Contains(ua, token) {
			return true
		}
	}
	return false
}

func (c *Client) buildCommonParams(method, bizContent string) url.Values {
	params := url.Values{}
	params.Set("app_id", c.appID)
	params.Set("method", method)
	params.Set("format", "JSON")
	params.Set("charset", "utf-8")
	params.Set("sign_type", signTypeRSA2)
	params.Set("timestamp", c.nowFunc().In(beijingZone).Format("2006-01-02 15:04:05"))
	params.Set("version", "1.0")
	params.Set("biz_content", bizContent)
	return params
}

func (c *Client) signRequestParams(params url.Values) error {
	content := buildSignContent(params, false)
	sig, err := signRSA2(c.privateKey, content)
	if err != nil {
		return err
	}
	params.Set("sign", sig)
	return nil
}

// buildSignContent builds the canonical Alipay k1=v1&k2=v2 string sorted by ASCII key order.
// excludeSignType is false when signing outbound requests and true when verifying callbacks.
func buildSignContent(params url.Values, excludeSignType bool) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "sign" {
			continue
		}
		if excludeSignType && k == "sign_type" {
			continue
		}
		if len(params[k]) == 0 || params.Get(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var builder strings.Builder
	for i, k := range keys {
		if i > 0 {
			builder.WriteByte('&')
		}
		builder.WriteString(k)
		builder.WriteByte('=')
		builder.WriteString(params.Get(k))
	}
	return builder.String()
}

func signRSA2(privKey *rsa.PrivateKey, content string) (string, error) {
	digest := sha256.Sum256([]byte(content))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign alipay RSA2 payload: %w", err)
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func verifyRSA2(pubKey *rsa.PublicKey, content, sigBase64 string) error {
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigBase64))
	if err != nil {
		return fmt.Errorf("%w: decode base64: %v", ErrInvalidSignature, err)
	}
	digest := sha256.Sum256([]byte(content))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return ErrInvalidSignature
	}
	return nil
}

// ParsePrivateKey parses a raw base64 or PEM-encoded RSA private key (PKCS#8 or PKCS#1).
func ParsePrivateKey(raw string) (*rsa.PrivateKey, error) {
	der, err := decodeKeyMaterial(raw)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("key is not an RSA private key")
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return rsaKey, nil
	}
	return nil, errors.New("unsupported RSA private key format")
}

// ParsePublicKey parses a raw base64 or PEM-encoded RSA public key (PKIX or PKCS#1).
func ParsePublicKey(raw string) (*rsa.PublicKey, error) {
	der, err := decodeKeyMaterial(raw)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("key is not an RSA public key")
	}
	if rsaKey, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return rsaKey, nil
	}
	return nil, errors.New("unsupported RSA public key format")
}

func decodeKeyMaterial(raw string) ([]byte, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil, errors.New("empty key material")
	}
	var builder strings.Builder
	for line := range strings.SplitSeq(cleaned, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-----") {
			continue
		}
		builder.WriteString(line)
	}
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, builder.String())
	if compact == "" {
		return nil, errors.New("empty key material")
	}
	der, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, fmt.Errorf("decode key base64: %w", err)
	}
	return der, nil
}

// extractJSONObjectRaw returns the exact raw JSON object substring for a top-level key,
// preserving escaping and field order as required by Alipay's response signature verification.
// It scans JSON syntax at top-level depth so matching substrings inside nested objects or
// string values are never misidentified as the target key.
func extractJSONObjectRaw(raw []byte, key string) (string, error) {
	pos := skipJSONWhitespace(raw, 0)
	if pos >= len(raw) || raw[pos] != '{' {
		return "", fmt.Errorf("response is not a JSON object")
	}
	pos++

	for {
		pos = skipJSONWhitespace(raw, pos)
		if pos >= len(raw) {
			return "", fmt.Errorf("unterminated JSON object")
		}
		if raw[pos] == '}' {
			return "", fmt.Errorf("missing key %q in response", key)
		}

		keyEnd, err := scanJSONString(raw, pos)
		if err != nil {
			return "", fmt.Errorf("malformed JSON key: %w", err)
		}
		var fieldName string
		if err := common.Unmarshal(raw[pos:keyEnd], &fieldName); err != nil {
			return "", fmt.Errorf("decode JSON key: %w", err)
		}

		pos = skipJSONWhitespace(raw, keyEnd)
		if pos >= len(raw) || raw[pos] != ':' {
			return "", fmt.Errorf("malformed JSON after key %q", fieldName)
		}
		pos = skipJSONWhitespace(raw, pos+1)
		if pos >= len(raw) {
			return "", fmt.Errorf("missing value for key %q", fieldName)
		}

		valEnd, err := scanJSONValue(raw, pos)
		if err != nil {
			return "", fmt.Errorf("malformed JSON value for key %q: %w", fieldName, err)
		}

		if fieldName == key {
			if raw[pos] != '{' {
				return "", fmt.Errorf("value for key %q is not a JSON object", key)
			}
			return string(raw[pos:valEnd]), nil
		}

		pos = skipJSONWhitespace(raw, valEnd)
		if pos >= len(raw) {
			return "", fmt.Errorf("unterminated JSON object")
		}
		if raw[pos] == ',' {
			pos++
			continue
		}
		if raw[pos] == '}' {
			return "", fmt.Errorf("missing key %q in response", key)
		}
		return "", fmt.Errorf("unexpected JSON token %q", raw[pos])
	}
}

func skipJSONWhitespace(raw []byte, pos int) int {
	for pos < len(raw) && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == '\r' || raw[pos] == '\n') {
		pos++
	}
	return pos
}

func scanJSONString(raw []byte, start int) (int, error) {
	if start >= len(raw) || raw[start] != '"' {
		return 0, errors.New("expected JSON string")
	}
	escaped := false
	for i := start + 1; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return i + 1, nil
		}
	}
	return 0, errors.New("unterminated JSON string")
}

func scanJSONValue(raw []byte, start int) (int, error) {
	if start >= len(raw) {
		return 0, errors.New("unexpected end of JSON")
	}
	switch raw[start] {
	case '"':
		return scanJSONString(raw, start)
	case '{', '[':
		open := raw[start]
		closeCh := byte('}')
		if open == '[' {
			closeCh = ']'
		}
		depth := 0
		inString := false
		escaped := false
		for i := start; i < len(raw); i++ {
			ch := raw[i]
			if inString {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == '"' {
					inString = false
				}
				continue
			}
			switch ch {
			case '"':
				inString = true
			case open:
				depth++
			case closeCh:
				depth--
				if depth == 0 {
					return i + 1, nil
				}
			}
		}
		return 0, errors.New("unterminated JSON container")
	default:
		i := start
		for i < len(raw) {
			switch raw[i] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				return i, nil
			}
			i++
		}
		return i, nil
	}
}
