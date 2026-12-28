package pipeline

import (
	"slices"
	"strings"
	"testing"
)

func TestSourceWarningsNameTheReason(t *testing.T) {
	got := sourceWarnings([]string{"pexels: HTTP 429", "pexels: HTTP 429", "pixabay: HTTP 400", "commons: URLError"})
	if len(got) != 3 || !strings.Contains(got[0], "ліміт запитів") || !strings.Contains(got[1], "ключ не прийнято") || !strings.Contains(got[2], "не відповів") {
		t.Fatal(got)
	}
	if text := "пошук не знайшов відео потрібної тривалості"; sourceWords(text) != text || !slices.Equal(sourceWarnings(nil), []string{}) {
		t.Fatal("чужий текст змінено")
	}
}
