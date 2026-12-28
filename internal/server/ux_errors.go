package server

import (
	"regexp"
	"strings"
)

// UXErrorInfo presents a raw technical error in plain Ukrainian with saved-state assurance and a safe support code.
type UXErrorInfo struct {
	Code         string `json:"code"`
	Title        string `json:"title"`
	Message      string `json:"message"`
	Saved        string `json:"saved"`
	ActionLabel  string `json:"action_label"`
	ActionRoute  string `json:"action_route,omitempty"`
	ActionTab    string `json:"action_tab,omitempty"`
	ActionKey    string `json:"action_key,omitempty"`
	BlockRetry   bool   `json:"block_retry,omitempty"`
	ExternalNote string `json:"external_note,omitempty"`
}

var (
	reWinPath  = regexp.MustCompile(`[A-Za-z]:\\[^\s"'<>|;,()]+`)
	reUnixPath = regexp.MustCompile(`/(?:home|Users|var|tmp|opt|etc)/[^\s"'<>|;,()]+`)
	reSecretKV = regexp.MustCompile(`(?i)(api[_-]?key|token|secret|password|authorization)\s*[:=]\s*\S+`)
)

// ScrubUXDetail removes filesystem paths, secrets, and raw stack identifiers from diagnostic excerpts.
func ScrubUXDetail(raw string) string {
	s := reSecretKV.ReplaceAllString(raw, "$1=[приховано]")
	s = reWinPath.ReplaceAllString(s, "[локальний шлях]")
	s = reUnixPath.ReplaceAllString(s, "[локальний шлях]")
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 240 {
		s = string([]rune(s)[:240]) + "…"
	}
	return s
}

// TranslateUXError maps internal/OS/Python/DPAPI/network errors into honest Ukrainian guidance for buyers (UX4/F03).
func TranslateUXError(raw, language string) UXErrorInfo {
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "dpapi") || strings.Contains(low, "vault") || strings.Contains(low, "protect") || strings.Contains(low, "захистила ключ") || strings.Contains(low, "сховище ключів") || strings.Contains(low, "cryptprotectdata"):
		return UXErrorInfo{
			Code:        "FR-VAULT-DPAPI",
			Title:       "Ключ не збережено",
			Message:     "Ключ не збережено. Перевірте доступ до захищеного сховища цього користувача",
			Saved:       "Попередній робочий ключ і ваші чернетки не змінено.",
			ActionLabel: "Перевірити доступ",
			ActionTab:   "integrations",
			ActionKey:   "vault",
		}
	case (strings.Contains(low, "piper") || strings.Contains(low, "kokoro") || strings.Contains(low, "tts") || strings.Contains(low, "voice") || strings.Contains(low, "голос")) &&
		(strings.Contains(low, "permissionerror") || strings.Contains(low, "errno 13") || strings.Contains(low, "access is denied") || strings.Contains(low, "not found") || strings.Contains(low, "не вдалося") || strings.Contains(low, "відсутн")):
		langWord := "обраний"
		switch {
		case strings.HasPrefix(strings.ToLower(language), "uk"), strings.Contains(low, "uk-ua"), strings.Contains(low, "україн"):
			langWord = "український"
		case strings.HasPrefix(strings.ToLower(language), "en"):
			langWord = "англійський"
		case strings.HasPrefix(strings.ToLower(language), "de"):
			langWord = "німецький"
		case strings.HasPrefix(strings.ToLower(language), "fr"):
			langWord = "французький"
		}
		return UXErrorInfo{
			Code:        "FR-VOICE-IO",
			Title:       "Голос недоступний",
			Message:     "Не вдалося прочитати " + langWord + " голос. Ваш текст збережено",
			Saved:       "Текст і додані кліпи збережено. Після перевірки повториться лише озвучка.",
			ActionLabel: "Перевірити голос",
			ActionTab:   "setup",
			ActionKey:   "voice-uk",
		}
	case strings.Contains(low, "no space") || strings.Contains(low, "disk full") || strings.Contains(low, "мало місця") || strings.Contains(low, "бракує місця") || strings.Contains(low, "507"):
		return UXErrorInfo{
			Code:        "FR-DISK-LOW",
			Title:       "Бракує місця на диску",
			Message:     "Для завершення бракує місця на диску. Уже завантажене збережено",
			Saved:       "Чернетка та завантажені частини не видалялися.",
			ActionLabel: "Перевірити знову",
			ActionTab:   "storage",
			ActionKey:   "disk",
		}
	case strings.Contains(low, "invalid data") || strings.Contains(low, "moov atom") || strings.Contains(low, "unreadable") || strings.Contains(low, "кліп не") || strings.Contains(low, "пошкоджен") && strings.Contains(low, "mp4"):
		return UXErrorInfo{
			Code:        "FR-CLIP-READ",
			Title:       "Кліп не відкривається",
			Message:     "Цей кліп не відкривається. Інші кліпи залишилися",
			Saved:       "Ваш текст і решта доданих кліпів збережено.",
			ActionLabel: "Замінити кліп",
			ActionRoute: "videos/start",
		}
	case strings.Contains(low, "session expired") || strings.Contains(low, "needs_login") || strings.Contains(low, "relogin") || strings.Contains(low, "сеанс") || strings.Contains(low, "сесія") || strings.Contains(low, "401") && strings.Contains(low, "канал"):
		return UXErrorInfo{
			Code:        "FR-SESSION-EXPIRED",
			Title:       "Сеанс каналу закінчився",
			Message:     "Увійдіть у вибраний канал знову. Чернетка чекає",
			Saved:       "Готове відео й текст збережено. Нічого не відправлено.",
			ActionLabel: "Відновити доступ",
			ActionTab:   "integrations",
			ActionKey:   "meta:instagram",
		}
	case strings.Contains(low, "verify_if_published") || strings.Contains(low, "lost response") || strings.Contains(low, "відповідь загубилася") || strings.Contains(low, "невідомий результат") || strings.Contains(low, "eof") && strings.Contains(low, "publish"):
		return UXErrorInfo{
			Code:         "FR-EXT-UNKNOWN",
			Title:        "Потрібна звірка результату",
			Message:      "Сервіс міг прийняти запит. Повторну відправку призупинено",
			Saved:        "Щоб уникнути дубля або повторної оплати, автоматичний повтор заблоковано.",
			ActionLabel:  "Звірити результат",
			BlockRetry:   true,
			ExternalNote: "Зупинка локальної роботи не скасовує запит, який уже прийняла зовнішня сторона.",
		}
	case strings.Contains(low, "permissionerror") || strings.Contains(low, "errno 13") || strings.Contains(low, "access is denied"):
		return UXErrorInfo{
			Code:        "FR-FS-DENIED",
			Title:       "Немає доступу до файла",
			Message:     "Система не дозволила прочитати або записати файл. Ваші дані збережено",
			Saved:       "Вихідні файли й чернетки не змінено.",
			ActionLabel: "Перевірити систему",
			ActionTab:   "support",
		}
	default:
		return UXErrorInfo{
			Code:        "FR-GENERIC",
			Title:       "Роботу зупинено",
			Message:     "Не вдалося завершити цю дію. Готові частини роботи збережено",
			Saved:       "Можна безпечно повторити дію або відкрити подробиці для підтримки.",
			ActionLabel: "Відкрити підтримку",
			ActionTab:   "support",
		}
	}
}
