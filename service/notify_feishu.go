package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

const feishuMaxResponseBytes = 64 * 1024

var (
	feishuHTMLBreakPattern  = regexp.MustCompile(`(?i)<br\s*/?>`)
	feishuHTMLAnchorPattern = regexp.MustCompile(`(?i)<a\s+href=['"]([^'"]+)['"][^>]*>(.*?)</a>`)
	feishuNowFunc           = time.Now
)

type feishuNotifyChannel struct{}

func init() {
	RegisterNotifyChannel(feishuNotifyChannel{})
}

func (feishuNotifyChannel) Type() string {
	return dto.NotifyTypeFeishu
}

func (feishuNotifyChannel) Validate(setting dto.UserSetting) string {
	webhookURL := strings.TrimSpace(setting.FeishuWebhookUrl)
	if webhookURL == "" {
		return "Feishu webhook URL cannot be empty"
	}
	parsed, err := url.ParseRequestURI(webhookURL)
	if err != nil || parsed.Host == "" {
		return "Invalid Feishu webhook URL"
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "URL must start with http:// or https://"
	}
	return ""
}

func (feishuNotifyChannel) Clear(setting *dto.UserSetting) {
	setting.FeishuWebhookUrl = ""
	setting.FeishuWebhookSecret = ""
}

func (feishuNotifyChannel) Apply(dst *dto.UserSetting, src dto.UserSetting) {
	dst.FeishuWebhookUrl = strings.TrimSpace(src.FeishuWebhookUrl)
	dst.FeishuWebhookSecret = strings.TrimSpace(src.FeishuWebhookSecret)
}

func (feishuNotifyChannel) Send(userId int, setting dto.UserSetting, data dto.Notify) error {
	webhookURL := strings.TrimSpace(setting.FeishuWebhookUrl)
	if webhookURL == "" {
		common.SysLog(common.LogText("user %d has no feishu webhook url, skip sending feishu", userId))
		return nil
	}
	return SendFeishuNotify(webhookURL, strings.TrimSpace(setting.FeishuWebhookSecret), data)
}

type feishuBotPayload struct {
	Timestamp string            `json:"timestamp,omitempty"`
	Sign      string            `json:"sign,omitempty"`
	MsgType   string            `json:"msg_type"`
	Card      feishuMessageCard `json:"card"`
}

type feishuMessageCard struct {
	Config   feishuCardConfig    `json:"config"`
	Header   feishuCardHeader    `json:"header"`
	Elements []feishuCardElement `json:"elements"`
}

type feishuCardConfig struct {
	WideScreenMode bool `json:"wide_screen_mode"`
}

type feishuCardHeader struct {
	Title    feishuCardText `json:"title"`
	Template string         `json:"template"`
}

type feishuCardElement struct {
	Tag  string         `json:"tag"`
	Text feishuCardText `json:"text"`
}

type feishuCardText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type feishuBotResponse struct {
	Code          int    `json:"code"`
	Msg           string `json:"msg"`
	StatusCode    int    `json:"StatusCode"`
	StatusMessage string `json:"StatusMessage"`
}

// generateFeishuSign computes the Feishu/Lark custom bot HMAC-SHA256 signature.
// Per Feishu's bot webhook spec, "<timestamp>\n<secret>" is used as the HMAC key
// with an empty message body, then Base64-encoded.
func generateFeishuSign(secret string, timestamp int64) string {
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
	h := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func formatFeishuContent(data dto.Notify) string {
	content := data.Content
	for _, value := range data.Values {
		content = strings.Replace(content, dto.ContentValueParam, fmt.Sprintf("%v", value), 1)
	}
	content = feishuHTMLBreakPattern.ReplaceAllString(content, "\n")
	content = feishuHTMLAnchorPattern.ReplaceAllString(content, "[$2]($1)")
	return strings.TrimSpace(content)
}

func feishuCardTemplate(notifyType string) string {
	switch {
	case notifyType == dto.NotifyTypeQuotaExceed:
		return "orange"
	case strings.HasPrefix(notifyType, dto.NotifyTypeChannelUpdate+"_") &&
		strings.HasSuffix(notifyType, "_"+strconv.Itoa(common.ChannelStatusAutoDisabled)):
		return "red"
	case strings.HasPrefix(notifyType, dto.NotifyTypeChannelUpdate+"_") &&
		strings.HasSuffix(notifyType, "_"+strconv.Itoa(common.ChannelStatusEnabled)):
		return "green"
	default:
		return "blue"
	}
}

func buildFeishuPayload(secret string, data dto.Notify, now time.Time) feishuBotPayload {
	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = "Notification"
	}
	payload := feishuBotPayload{
		MsgType: "interactive",
		Card: feishuMessageCard{
			Config: feishuCardConfig{WideScreenMode: true},
			Header: feishuCardHeader{
				Title: feishuCardText{
					Tag:     "plain_text",
					Content: title,
				},
				Template: feishuCardTemplate(data.Type),
			},
			Elements: []feishuCardElement{
				{
					Tag: "div",
					Text: feishuCardText{
						Tag:     "lark_md",
						Content: formatFeishuContent(data),
					},
				},
			},
		},
	}
	if secret != "" {
		ts := now.Unix()
		payload.Timestamp = strconv.FormatInt(ts, 10)
		payload.Sign = generateFeishuSign(secret, ts)
	}
	return payload
}

// SendFeishuNotify sends a notification card to a Feishu/Lark custom bot webhook.
func SendFeishuNotify(webhookURL string, secret string, data dto.Notify) error {
	payload := buildFeishuPayload(secret, data, feishuNowFunc())
	payloadBytes, err := common.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal feishu payload: %w", err)
	}

	var resp *http.Response
	if system_setting.EnableWorker() {
		workerReq := &WorkerRequest{
			URL:    webhookURL,
			Key:    system_setting.WorkerValidKey,
			Method: http.MethodPost,
			Headers: map[string]string{
				"Content-Type": "application/json; charset=utf-8",
				"User-Agent":   "NewAPI-Feishu-Notify/1.0",
			},
			Body: payloadBytes,
		}
		resp, err = DoWorkerRequest(workerReq)
		if err != nil {
			return fmt.Errorf("failed to send feishu request through worker: %w", err)
		}
	} else {
		if err := ValidateSSRFProtectedFetchURL(webhookURL); err != nil {
			return fmt.Errorf("request reject: %w", err)
		}
		req, err := http.NewRequest(http.MethodPost, webhookURL, bytes.NewBuffer(payloadBytes))
		if err != nil {
			return fmt.Errorf("failed to create feishu request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("User-Agent", "NewAPI-Feishu-Notify/1.0")

		client := GetSSRFProtectedHTTPClient()
		resp, err = client.Do(req)
		if err != nil {
			return fmt.Errorf("failed to send feishu request: %w", err)
		}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, feishuMaxResponseBytes))
	if err != nil {
		return fmt.Errorf("failed to read feishu response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("feishu request failed with status code: %d", resp.StatusCode)
	}

	// Feishu webhook API often returns HTTP 200 with a non-zero business error code.
	if len(bytes.TrimSpace(body)) > 0 {
		var result feishuBotResponse
		if err := common.Unmarshal(body, &result); err != nil {
			return fmt.Errorf("failed to decode feishu response: %w", err)
		}
		if result.Code != 0 {
			return fmt.Errorf("feishu webhook error (%d): %s", result.Code, result.Msg)
		}
		if result.StatusCode != 0 {
			return fmt.Errorf("feishu webhook error (%d): %s", result.StatusCode, result.StatusMessage)
		}
	}
	return nil
}
