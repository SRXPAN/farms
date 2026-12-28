package server

import (
	"strings"
	"testing"
)

func TestTranslateUXErrorsSixScenarios(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		lang       string
		wantCode   string
		wantSubstr string
		wantBlock  bool
	}{
		{
			name:       "voice_permission_error",
			raw:        `PermissionError: [Errno 13] Permission denied: 'C:\Users\Іван\tools\models\piper\uk_UA-lada-x_low.onnx'`,
			lang:       "uk-UA",
			wantCode:   "FR-VOICE-IO",
			wantSubstr: "Не вдалося прочитати український голос. Ваш текст збережено",
		},
		{
			name:       "dpapi_refusal",
			raw:        "CryptProtectData failed: Windows не захистила ключі (DPAPI denied)",
			lang:       "uk-UA",
			wantCode:   "FR-VAULT-DPAPI",
			wantSubstr: "Ключ не збережено. Перевірте доступ до захищеного сховища цього користувача",
		},
		{
			name:       "disk_low",
			raw:        "HTTP 507: мало місця на диску",
			lang:       "uk-UA",
			wantCode:   "FR-DISK-LOW",
			wantSubstr: "Уже завантажене збережено",
		},
		{
			name:       "unreadable_clip",
			raw:        "moov atom not found: invalid data in uploaded mp4",
			lang:       "uk-UA",
			wantCode:   "FR-CLIP-READ",
			wantSubstr: "Цей кліп не відкривається. Інші кліпи залишилися",
		},
		{
			name:       "expired_session",
			raw:        "NEEDS_LOGIN: session expired on channel",
			lang:       "uk-UA",
			wantCode:   "FR-SESSION-EXPIRED",
			wantSubstr: "Увійдіть у вибраний канал знову. Чернетка чекає",
		},
		{
			name:       "lost_external_response",
			raw:        "VERIFY_IF_PUBLISHED: lost response during publish",
			lang:       "uk-UA",
			wantCode:   "FR-EXT-UNKNOWN",
			wantSubstr: "Сервіс міг прийняти запит. Повторну відправку призупинено",
			wantBlock:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := TranslateUXError(tc.raw, tc.lang)
			if info.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", info.Code, tc.wantCode)
			}
			if !strings.Contains(info.Message, tc.wantSubstr) {
				t.Fatalf("message = %q, want substring %q", info.Message, tc.wantSubstr)
			}
			if info.BlockRetry != tc.wantBlock {
				t.Fatalf("block_retry = %v, want %v", info.BlockRetry, tc.wantBlock)
			}
			for _, bad := range []string{"PermissionError", "Errno 13", "C:\\Users", "CryptProtectData", "moov atom"} {
				if strings.Contains(info.Message, bad) {
					t.Errorf("raw technical token %q leaked into buyer message %q", bad, info.Message)
				}
			}
		})
	}
}

func TestScrubUXDetailHidesPathsAndSecrets(t *testing.T) {
	raw := `error api_key=sk-SECRET123456 at C:\Users\Owner\secret.env and /home/owner/.env`
	got := ScrubUXDetail(raw)
	for _, forbidden := range []string{"sk-SECRET123456", `C:\Users\Owner`, "/home/owner"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("secret or path leaked: %q in %q", forbidden, got)
		}
	}
}
