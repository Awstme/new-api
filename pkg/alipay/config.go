package alipay

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

const (
	ConfigNamespace = "alipay_setting"

	OptionKeyEnabled         = ConfigNamespace + ".enabled"
	OptionKeyAppID           = ConfigNamespace + ".app_id"
	OptionKeyPrivateKey      = ConfigNamespace + ".private_key"
	OptionKeyAlipayPublicKey = ConfigNamespace + ".alipay_public_key"
	OptionKeySandbox         = ConfigNamespace + ".sandbox"
	OptionKeyMinTopUp        = ConfigNamespace + ".min_top_up"
	OptionKeyNotifyURL       = ConfigNamespace + ".notify_url"
	OptionKeyReturnURL       = ConfigNamespace + ".return_url"
	OptionKeyDisplayName     = ConfigNamespace + ".display_name"
)

// Config holds the official Alipay RSA2 gateway settings.
// Field json tags map directly to Option keys under "alipay_setting.*".
// Note: "private_key" ends with "private_key" so controller.GetOptions
// automatically redacts it from GET /api/option/.
type Config struct {
	Enabled         bool    `json:"enabled"`
	AppID           string  `json:"app_id"`
	PrivateKey      string  `json:"private_key"`
	AlipayPublicKey string  `json:"alipay_public_key"`
	Sandbox         bool    `json:"sandbox"`
	MinTopUp        float64 `json:"min_top_up"`
	NotifyURL       string  `json:"notify_url"`
	ReturnURL       string  `json:"return_url"`
	DisplayName     string  `json:"display_name"`
}

var defaultConfig = Config{
	DisplayName: "Alipay",
}

func init() {
	config.GlobalConfig.Register(ConfigNamespace, &defaultConfig)
}

// GetConfig returns a concurrency-safe snapshot of the current Alipay settings.
func GetConfig() Config {
	common.OptionMapRWMutex.RLock()
	cfg := defaultConfig
	common.OptionMapRWMutex.RUnlock()
	return cfg
}

// SetConfigForTest replaces the in-memory Alipay settings and returns a cleanup func.
func SetConfigForTest(cfg Config) func() {
	common.OptionMapRWMutex.Lock()
	prev := defaultConfig
	defaultConfig = cfg
	common.OptionMapRWMutex.Unlock()
	return func() {
		common.OptionMapRWMutex.Lock()
		defaultConfig = prev
		common.OptionMapRWMutex.Unlock()
	}
}

// IsConfigured reports whether Alipay official gateway is enabled with required RSA2 credentials.
func IsConfigured() bool {
	cfg := GetConfig()
	return cfg.Enabled &&
		strings.TrimSpace(cfg.AppID) != "" &&
		strings.TrimSpace(cfg.PrivateKey) != "" &&
		strings.TrimSpace(cfg.AlipayPublicKey) != ""
}

// ValidateOption validates individual alipay_setting.* option updates before persistence.
func ValidateOption(key, value string) error {
	trimmed := strings.TrimSpace(value)
	switch key {
	case OptionKeyEnabled:
		if strings.EqualFold(trimmed, "true") {
			cfg := GetConfig()
			if strings.TrimSpace(cfg.AppID) == "" ||
				strings.TrimSpace(cfg.PrivateKey) == "" ||
				strings.TrimSpace(cfg.AlipayPublicKey) == "" {
				return common.NewMessage("Cannot enable Alipay Official. Enter AppID, application private key, and Alipay public key first.")
			}
		}
	case OptionKeyPrivateKey:
		if trimmed == "" {
			return nil
		}
		if _, err := ParsePrivateKey(trimmed); err != nil {
			return common.NewMessage("Invalid Alipay application private key")
		}
	case OptionKeyAlipayPublicKey:
		if trimmed == "" {
			return nil
		}
		if _, err := ParsePublicKey(trimmed); err != nil {
			return common.NewMessage("Invalid Alipay public key")
		}
	case OptionKeyNotifyURL, OptionKeyReturnURL:
		if trimmed == "" {
			return nil
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return common.NewMessage("Invalid callback URL")
		}
	case OptionKeyMinTopUp:
		if trimmed == "" {
			return nil
		}
		v, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || v < 0 {
			return common.NewMessage("Minimum top-up amount cannot be negative")
		}
	}
	return nil
}
