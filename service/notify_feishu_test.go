package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildFeishuPayloadAndSign(t *testing.T) {
	fixedNow := time.Unix(1700000000, 0)

	t.Run("signed quota exceed card converts html and sets orange header", func(t *testing.T) {
		secret := "demo-secret"
		notify := dto.NewNotify(
			dto.NotifyTypeQuotaExceed,
			"Your quota is running low",
			"Remaining: {{value}}.<br/>Top-up link: <a href='https://example.com/wallet'>https://example.com/wallet</a>",
			[]any{"$0.50"},
		)
		payload := buildFeishuPayload(secret, notify, fixedNow)

		expectedHMAC := hmac.New(sha256.New, []byte(fmt.Sprintf("%d\n%s", fixedNow.Unix(), secret)))
		expectedSign := base64.StdEncoding.EncodeToString(expectedHMAC.Sum(nil))

		assert.Equal(t, "1700000000", payload.Timestamp)
		assert.Equal(t, expectedSign, payload.Sign)
		assert.Equal(t, "interactive", payload.MsgType)
		assert.True(t, payload.Card.Config.WideScreenMode)
		assert.Equal(t, "orange", payload.Card.Header.Template)
		assert.Equal(t, "Your quota is running low", payload.Card.Header.Title.Content)
		require.Len(t, payload.Card.Elements, 1)
		assert.Equal(t, "lark_md", payload.Card.Elements[0].Text.Tag)
		assert.Equal(t, "Remaining: $0.50.\nTop-up link: [https://example.com/wallet](https://example.com/wallet)", payload.Card.Elements[0].Text.Content)
	})

	t.Run("unsigned payload omits timestamp and sign and maps header colors", func(t *testing.T) {
		cases := []struct {
			notifyType string
			wantColor  string
		}{
			{formatNotifyType(1, common.ChannelStatusAutoDisabled), "red"},
			{formatNotifyType(1, common.ChannelStatusEnabled), "green"},
			{dto.NotifyTypeChannelTest, "blue"},
			{dto.NotifyTypeChannelUpdate, "blue"},
		}
		for _, tc := range cases {
			payload := buildFeishuPayload("", dto.NewNotify(tc.notifyType, "", "body", nil), fixedNow)
			assert.Empty(t, payload.Timestamp)
			assert.Empty(t, payload.Sign)
			assert.Equal(t, "Notification", payload.Card.Header.Title.Content)
			assert.Equal(t, tc.wantColor, payload.Card.Header.Template)
		}
	})
}

func TestSendFeishuNotifyAndNotifyUserDispatch(t *testing.T) {
	previousClient, previousWorker := httpClient, system_setting.WorkerUrl
	previousCache, previousRedis := common.MemoryCacheEnabled, common.RedisEnabled
	previousNotifyLimit := constant.NotifyLimitCount
	previousNow := feishuNowFunc
	fetch := system_setting.GetFetchSetting()
	previousFetch := *fetch
	t.Cleanup(func() {
		httpClient, system_setting.WorkerUrl = previousClient, previousWorker
		common.MemoryCacheEnabled, common.RedisEnabled = previousCache, previousRedis
		constant.NotifyLimitCount = previousNotifyLimit
		feishuNowFunc = previousNow
		*fetch = previousFetch
	})

	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	constant.NotifyLimitCount = 100
	system_setting.WorkerUrl = ""
	fetch.EnableSSRFProtection = false
	feishuNowFunc = func() time.Time { return time.Unix(1700000000, 0) }

	t.Run("dispatches signed payload via NotifyUser and handles Feishu response codes", func(t *testing.T) {
		cases := []struct {
			name       string
			statusCode int
			respBody   string
			wantErr    string
		}{
			{
				name:       "feishu success",
				statusCode: http.StatusOK,
				respBody:   `{"code":0,"msg":"success","StatusCode":0,"StatusMessage":"success"}`,
			},
			{
				name:       "feishu code error on http 200",
				statusCode: http.StatusOK,
				respBody:   `{"code":19021,"msg":"sign match fail"}`,
				wantErr:    "19021",
			},
			{
				name:       "feishu legacy StatusCode error on http 200",
				statusCode: http.StatusOK,
				respBody:   `{"StatusCode":19001,"StatusMessage":"param invalid"}`,
				wantErr:    "19001",
			},
			{
				name:       "non-json body on http 200 fails instead of silently succeeding",
				statusCode: http.StatusOK,
				respBody:   `<html>proxy error</html>`,
				wantErr:    "decode feishu response",
			},
			{
				name:       "http server error",
				statusCode: http.StatusBadGateway,
				respBody:   `bad gateway`,
				wantErr:    "502",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var received feishuBotPayload
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, http.MethodPost, r.Method)
					assert.NoError(t, common.DecodeJson(r.Body, &received))
					w.WriteHeader(tc.statusCode)
					_, _ = w.Write([]byte(tc.respBody))
				}))
				t.Cleanup(server.Close)
				httpClient = server.Client()

				err := NotifyUser(42, "", dto.UserSetting{
					NotifyType:          dto.NotifyTypeFeishu,
					FeishuWebhookUrl:    server.URL + "/open-apis/bot/v2/hook/test",
					FeishuWebhookSecret: "bot-secret",
				}, dto.NewNotify(dto.NotifyTypeChannelTest, "Channel test completed", "All tests passed", nil))

				if tc.wantErr == "" {
					require.NoError(t, err)
					assert.Equal(t, "interactive", received.MsgType)
					assert.Equal(t, "1700000000", received.Timestamp)
					assert.Equal(t, generateFeishuSign("bot-secret", 1700000000), received.Sign)
					assert.Equal(t, "Channel test completed", received.Card.Header.Title.Content)
				} else {
					require.Error(t, err)
					assert.Contains(t, err.Error(), tc.wantErr)
				}
			})
		}
	})

	t.Run("skips sending when feishu webhook url is empty", func(t *testing.T) {
		err := NotifyUser(42, "", dto.UserSetting{
			NotifyType: dto.NotifyTypeFeishu,
		}, dto.NewNotify(dto.NotifyTypeChannelTest, "Title", "Body", nil))
		assert.NoError(t, err)
	})

	t.Run("accepts case-insensitive http and https schemes in validation", func(t *testing.T) {
		assert.Empty(t, ValidateCustomNotifySetting(dto.NotifyTypeFeishu, dto.UserSetting{
			FeishuWebhookUrl: "HTTPS://open.feishu.cn/open-apis/bot/v2/hook/demo",
		}))
		assert.Equal(t, "URL must start with http:// or https://", ValidateCustomNotifySetting(dto.NotifyTypeFeishu, dto.UserSetting{
			FeishuWebhookUrl: "ftp://open.feishu.cn/hook",
		}))
	})
}
