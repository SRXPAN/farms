package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/toolchain"
)

// EnvMarker lies in an environment built by the installed program (internal/components). Such an adapter starts with
// its own Python: a buyer has no uv, and nothing may be resolved or downloaded in the middle of a job.
const EnvMarker = "component.json"

// MissingPartError means a component of the program is not installed. The text is shown to a person as it is.
// Extra marks what the page of components does not offer: sending a person there would be a dead end.
type MissingPartError struct {
	Title string
	Extra bool
}

func (e *MissingPartError) Error() string {
	if e.Extra {
		return fmt.Sprintf("«%s» не входить до встановленої програми. Монтаж працює без нього", e.Title)
	}
	return fmt.Sprintf("Не встановлено компонент «%s». Відкрийте «Налаштування» → «Встановлення»", e.Title)
}

// IsMissingPart returns the error a person can act on, or nil.
func IsMissingPart(err error) error {
	var missing *MissingPartError
	if errors.As(err, &missing) {
		return missing
	}
	return nil
}

var partTitles = map[string]string{
	"footage_scout": "Перевірка кадрів", "tts": "Озвучення", "ffmpeg_stable_ts": "Монтаж", "yt_dlp": "Завантаження за посиланням",
	"faster_whisper": "Розпізнавання мови", "article_extract": "Читання статей", "semantic_embed": "Пошук схожих тем",
	"camoufox_browser": "Браузер для публікації", "adb_android": "Публікація з телефона",
}

// The adapters «Встановлення» brings, the same three as components.BaseAdapters.
var baseParts = []string{"footage_scout", "tts", "ffmpeg_stable_ts"}

// MissingPart names the component an adapter belongs to.
func MissingPart(adapterDir string) error {
	name := filepath.Base(adapterDir)
	extra := !slices.Contains(baseParts, name)
	if title := partTitles[name]; title != "" {
		name = title
	}
	return &MissingPartError{Title: name, Extra: extra}
}

// entryFor turns "uv run … main.py" into the Python of a prepared environment. A checkout keeps its uv.
func entryFor(layout toolchain.Layout, adapterDir string, entry []string) ([]string, error) {
	if len(entry) < 3 || adapterDir == "" || entry[0] != "uv" || entry[1] != "run" {
		return entry, nil
	}
	env := filepath.Join(adapterDir, ".venv")
	if _, err := os.Stat(filepath.Join(env, EnvMarker)); err == nil {
		for i, arg := range entry {
			if strings.HasSuffix(arg, ".py") {
				return append([]string{filepath.Join(env, "Scripts", "python.exe")}, entry[i:]...), nil
			}
		}
	}
	if _, _, err := layout.LookPath("uv"); err != nil {
		return nil, MissingPart(adapterDir)
	}
	return entry, nil
}
