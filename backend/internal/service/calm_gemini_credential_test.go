//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCalmGeminiRejectsForeignFallbackBeforeSending(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformAntigravity, ""} {
		t.Run(platform, func(t *testing.T) {
			account := &Account{Platform: platform, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "synthetic-key"}}
			if platform == PlatformOpenAI {
				account.Credentials["base_url"] = "https://relay.example.com"
			}
			svc, upstream := newGeminiSkippedWriteService(http.StatusOK, geminiRetryTestOKBody)
			c, rec := newGeminiNativeTestContext(t)
			_, err := svc.ForwardNative(context.Background(), c, account, "gemini-2.5-flash", "generateContent", false, []byte(`{"contents":[{"parts":[{"text":"hi"}]}]}`))
			require.Zero(t, upstream.calls)
			require.Error(t, err)
			require.Equal(t, http.StatusBadGateway, rec.Code)
			require.Equal(t, int64(rec.Code), gjson.Get(rec.Body.String(), "error.code").Int())

			c = calmGatewayContext()
			_, err = svc.Forward(context.Background(), c, account, []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}]}`))
			require.Zero(t, upstream.calls)
			require.Error(t, err)
			require.Equal(t, http.StatusBadGateway, c.Writer.Status())
		})
	}
}

func TestCalmGeminiNativeAllowsAntigravityRelay(t *testing.T) {
	svc, upstream := newGeminiSkippedWriteService(http.StatusOK, geminiRetryTestOKBody)
	account := &Account{Platform: PlatformAntigravity, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "synthetic-key", "base_url": "https://relay.example.com"}}
	c, _ := newGeminiNativeTestContext(t)
	_, err := svc.ForwardNative(context.Background(), c, account, "gemini-2.5-flash", "generateContent", false, []byte(`{"contents":[{"parts":[{"text":"hi"}]}]}`))
	require.NoError(t, err)
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, "relay.example.com", upstream.lastReq.URL.Hostname())
	require.Contains(t, upstream.lastReq.URL.Path, "/antigravity/")
}
