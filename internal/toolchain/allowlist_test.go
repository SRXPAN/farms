package toolchain

import (
	"slices"
	"testing"
)

func TestFilterAllowedEnvBlocksSecrets(t *testing.T) {
	src := []string{
		"PATH=C:\\Windows\\System32",
		"SYSTEMROOT=C:\\Windows",
		"TEMP=C:\\Temp",
		"PYTHONUTF8=1",
		"LLM_API_KEY=sk-secret",
		"TELEGRAM_BOT_TOKEN=123:abc",
		"META_ACCESS_TOKEN=eaag-secret",
		"PROXY_YT_1=http://user:pass@1.2.3.4:8080",
		"HTTP_PROXY=http://leak:8080",
		"AWS_SECRET_ACCESS_KEY=aws-secret",
		"RANDOM_HOST_SECRET=nope",
	}
	got := FilterAllowedEnv(src)
	for _, want := range []string{"PATH=C:\\Windows\\System32", "SYSTEMROOT=C:\\Windows", "TEMP=C:\\Temp", "PYTHONUTF8=1"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing expected safe var %q in %v", want, got)
		}
	}
	for _, forbidden := range []string{
		"LLM_API_KEY=sk-secret", "TELEGRAM_BOT_TOKEN=123:abc", "META_ACCESS_TOKEN=eaag-secret",
		"PROXY_YT_1=http://user:pass@1.2.3.4:8080", "HTTP_PROXY=http://leak:8080",
		"AWS_SECRET_ACCESS_KEY=aws-secret", "RANDOM_HOST_SECRET=nope",
	} {
		if slices.Contains(got, forbidden) {
			t.Errorf("secret/non-allowlisted var leaked: %q", forbidden)
		}
	}
}
