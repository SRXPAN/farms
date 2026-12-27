package sanity

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func loadTestGate(t *testing.T) *Gate {
	t.Helper()
	g, err := LoadDir(filepath.Join("..", "..", "config"))
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	return g
}

func TestSanitizeAndCheckMultilingual(t *testing.T) {
	g := loadTestGate(t)

	cases := []struct {
		name string
		lang string
		text string
	}{
		{"uk", "uk-UA", "Цей підхід дозволяє без зайвих зусиль побудувати систему та отримати стабільний результат для кожного бренду."},
		{"en", "en-US", "This workflow allows you to build a reliable pipeline and scale your videos without repeating the same edits."},
		{"pl", "pl-PL", "Ten sposób pozwala szybko zbudować własny system, który działa bardzo sprawnie i daje lepsze wyniki dla marki."},
		{"es", "es-ES", "Este método te permite construir un sistema rápido y confiable para mejorar los resultados de tu marca cada día."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := g.SanitizeAndCheck(tc.text, CheckOptions{Language: tc.lang})
			if err != nil {
				t.Fatalf("expected valid %s text to pass, got %v", tc.lang, err)
			}
			if out == "" {
				t.Fatalf("expected non-empty output")
			}
		})
	}
}

func TestLanguageMismatchAndRefusalsRejected(t *testing.T) {
	g := loadTestGate(t)

	if _, err := g.SanitizeAndCheck("This is clearly written in English with many words for the test.", CheckOptions{Language: "uk-UA"}); !errors.Is(err, ErrContentRejected) {
		t.Errorf("expected ErrContentRejected for EN text under uk-UA, got %v", err)
	}
	if _, err := g.SanitizeAndCheck("Ten system jest bardzo prosty i działa zawsze dla każdego nowego kanału.", CheckOptions{Language: "es-ES"}); !errors.Is(err, ErrContentRejected) {
		t.Errorf("expected ErrContentRejected for PL text under es-ES, got %v", err)
	}
	if _, err := g.SanitizeAndCheck("As an AI language model, I cannot assist with this video.", CheckOptions{Language: "en-US"}); !errors.Is(err, ErrContentRejected) {
		t.Errorf("expected ErrContentRejected for EN refusal, got %v", err)
	}
	if _, err := g.SanitizeAndCheck("Вибачте, але я не можу допомогти з цим запитом прямо зараз.", CheckOptions{Language: "uk-UA"}); !errors.Is(err, ErrContentRejected) {
		t.Errorf("expected ErrContentRejected for UK refusal, got %v", err)
	}
}

func TestShortUkrainianCaptionWithoutFunctionWords(t *testing.T) {
	g := loadTestGate(t)
	if _, err := g.SanitizeAndCheck("Вигадана кухня: два роботи готують піцу.", CheckOptions{Language: "uk-UA"}); err != nil {
		t.Errorf("a plain Ukrainian caption is refused: %v", err)
	}
	for _, text := range []string{"Вымышленная кухня: два робота готовят вкусную пиццу.", strings.Repeat("кухня роботи піца ", 6)} {
		if _, err := g.SanitizeAndCheck(text, CheckOptions{Language: "uk-UA"}); !errors.Is(err, ErrContentRejected) {
			t.Errorf("%q passes as Ukrainian: %v", text, err)
		}
	}
}

func TestBlacklistReplacementPreservesPunctuation(t *testing.T) {
	g := loadTestGate(t)

	outEN, err := g.SanitizeAndCheck("Avoid every crypto scam, because it can hurt your channel and audience.", CheckOptions{Language: "en-US"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(strings.ToLower(outEN), "scam") || !strings.Contains(outEN, "unfair scheme,") {
		t.Errorf("expected EN blacklist replacement preserving comma, got %q", outEN)
	}

	outUK, err := g.SanitizeAndCheck("Коли на ринку шахрайство, то це створює ризик для кожного бренду.", CheckOptions{Language: "uk-UA"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(strings.ToLower(outUK), "шахрайство") || !strings.Contains(outUK, "нечесна схема,") {
		t.Errorf("expected UK blacklist replacement preserving comma, got %q", outUK)
	}
}

func TestSpeakingRateWPMAndTTSDuration(t *testing.T) {
	g := loadTestGate(t)

	// 70 words in 30 seconds = 140 WPM -> inside [130..160].
	words70 := strings.Repeat("this is a great way to learn ", 10)
	if _, err := g.SanitizeAndCheck(words70, CheckOptions{Language: "en-US", TargetDurationSec: 30}); err != nil {
		t.Fatalf("140 WPM should pass, got %v", err)
	}

	// 20 words in 30 seconds = 40 WPM -> too slow.
	words20 := strings.Repeat("this is a great way ", 4)
	if _, err := g.SanitizeAndCheck(words20, CheckOptions{Language: "en-US", TargetDurationSec: 30}); !errors.Is(err, ErrContentRejected) {
		t.Errorf("40 WPM should fail with ErrContentRejected, got %v", err)
	}
}
