package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// notShipped are programs a developer needs or a buyer adds later. Without them an installed copy makes videos.
var notShipped = map[string]bool{"exiftool": true, "yt-dlp": true, "uv": true, "git": true, "node": true}

const (
	installHint = "Не встановлено. Відкрийте «Налаштування» → «Встановлення»"
	extraHint   = "Не входить до програми, для монтажу не потрібен"
	slowHint    = "Не відповів вчасно, але файл на місці. Повторіть, коли комп’ютер буде вільний"
	binWait     = 10 * time.Second
	binRetry    = 45 * time.Second // a loaded PC or an antivirus scan of a program that starts for the first time
	ttsWait     = 120 * time.Second
)

// timedOut tells a program that had no time from one that is broken.
func timedOut(ctx context.Context, err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
}

// runPatiently gives a slow program a second and longer chance.
func runPatiently(ctx context.Context, deps Deps, name string, args ...string) (out string, slow bool, err error) {
	for _, wait := range []time.Duration{deps.wait(binWait), deps.wait(binRetry)} {
		runCtx, cancel := context.WithTimeout(ctx, wait)
		out, err = deps.Run(runCtx, name, args...)
		slow = err != nil && timedOut(runCtx, err)
		cancel()
		if !slow || ctx.Err() != nil {
			break
		}
	}
	return out, slow, err
}

// wait shortens the limits in tests.
func (d Deps) wait(limit time.Duration) time.Duration {
	if d.waitScale > 0 {
		return limit / d.waitScale
	}
	return limit
}

// installedVoices replaces the verdict for a checkout, which has every voice: a buyer chooses the languages.
func installedVoices(checks []Check) []Check {
	voice, local := false, false
	for i := range checks {
		c := &checks[i]
		switch {
		case strings.HasPrefix(c.Name, "tts:local:"), strings.HasPrefix(c.Name, "tts:kokoro"):
			local = true
			voice = voice || c.Status != StatusSKIP
		}
	}
	if local && !voice {
		checks = append(checks, Check{Name: "tts:local", Status: StatusFAIL, Required: true, Detail: "Немає жодного голосу. Відкрийте «Налаштування» → «Встановлення»"})
	}
	return checks
}

func hasAdapter(root string, parts ...string) bool {
	_, err := os.Stat(filepath.Join(append([]string{root, "adapters"}, append(parts, "adapter.json")...)...))
	return err == nil
}
