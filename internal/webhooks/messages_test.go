package webhooks

import (
	"errors"
	"testing"

	"husky/internal/message"
	"husky/internal/store"
)

func TestEndpointProblemsHaveCodes(t *testing.T) {
	enabled := true
	for _, tc := range []struct {
		input      endpointInput
		code, text string
	}{
		{endpointInput{}, "webhook_name_invalid", "請填寫 1 至 100 字的端點名稱。"},
		{endpointInput{Name: "通知", Enabled: &enabled}, "webhook_event_required", "請至少選擇一個通知事件。"},
		{endpointInput{Name: "通知", Enabled: &enabled, Events: []string{"merge_failed"}, Format: formatSlack}, "chat_url_ref_required", "請設定聊天網址參照。"},
	} {
		_, err := outboundPolicy{}.validate(t.Context(), tc.input, endpointVersion{})
		var problem message.Error
		if !errors.Is(err, store.ErrInvalid) || !errors.As(err, &problem) || problem.ReasonCode != tc.code || problem.Reason != tc.text {
			t.Errorf("%+v: %v, %+v", tc.input, err, problem)
		}
	}
}
