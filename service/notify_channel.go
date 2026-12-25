package service

import (
	"sync"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// NotifyChannel defines an extensible user notification channel so custom
// channels remain cohesive and minimally coupled to core notification code.
type NotifyChannel interface {
	Type() string
	Validate(setting dto.UserSetting) string
	Clear(setting *dto.UserSetting)
	Apply(dst *dto.UserSetting, src dto.UserSetting)
	Send(userId int, setting dto.UserSetting, data dto.Notify) error
}

var (
	notifyChannelsMu sync.RWMutex
	notifyChannels   = map[string]NotifyChannel{}
)

// RegisterNotifyChannel registers a custom user notification channel by type.
func RegisterNotifyChannel(channel NotifyChannel) {
	if channel == nil || channel.Type() == "" {
		return
	}
	notifyChannelsMu.Lock()
	defer notifyChannelsMu.Unlock()
	notifyChannels[channel.Type()] = channel
}

func getNotifyChannel(notifyType string) (NotifyChannel, bool) {
	notifyChannelsMu.RLock()
	defer notifyChannelsMu.RUnlock()
	channel, ok := notifyChannels[notifyType]
	return channel, ok
}

// IsCustomNotifyType reports whether notifyType is handled by a registered channel.
func IsCustomNotifyType(notifyType string) bool {
	_, ok := getNotifyChannel(notifyType)
	return ok
}

// ValidateCustomNotifySetting validates channel-specific fields for a registered
// notification type and returns a frontend-translatable error message if invalid.
func ValidateCustomNotifySetting(notifyType string, setting dto.UserSetting) string {
	channel, ok := getNotifyChannel(notifyType)
	if !ok {
		return ""
	}
	return channel.Validate(setting)
}

// ClearCustomNotifySettings clears configuration fields for all registered custom channels.
func ClearCustomNotifySettings(setting *dto.UserSetting) {
	if setting == nil {
		return
	}
	notifyChannelsMu.RLock()
	defer notifyChannelsMu.RUnlock()
	for _, channel := range notifyChannels {
		channel.Clear(setting)
	}
}

// ApplyCustomNotifySetting applies channel-specific fields for a registered channel.
func ApplyCustomNotifySetting(dst *dto.UserSetting, src dto.UserSetting) {
	if dst == nil {
		return
	}
	channel, ok := getNotifyChannel(dst.NotifyType)
	if !ok {
		return
	}
	channel.Apply(dst, src)
}

// SendCustomNotify dispatches a notification through a registered custom channel.
func SendCustomNotify(userId int, userSetting dto.UserSetting, data dto.Notify) error {
	channel, ok := getNotifyChannel(userSetting.NotifyType)
	if !ok {
		return nil
	}
	return channel.Send(userId, userSetting, data)
}
