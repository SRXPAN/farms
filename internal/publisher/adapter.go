// Package publisher drives isolated, explicitly requested Studio uploads.
package publisher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

func proxy(c config.Config, a db.PublisherAccount) (string, error) {
	if a.ProxyKey == "" {
		return "", nil
	}
	if err := a.PublisherSettings.Validate(a.Platform); err != nil {
		return "", err
	}
	raw, ok := c.LookupSecret(a.ProxyKey)
	u, err := url.Parse(raw)
	if !ok || err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" ||
		(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return "", errors.New("перевірте налаштування proxy у .env")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("некоректний порт proxy")
	}
	return raw, nil
}

// No inherited publisher credentials in uv, Playwright or browser environments.
func safeEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if strings.Contains(key, "PROXY") || strings.Contains(key, "TOKEN") || strings.Contains(key, "SECRET") ||
			strings.Contains(key, "PASSWORD") || strings.HasSuffix(key, "_KEY") || key == "DEBUG" || key == "PWDEBUG" {
			continue
		}
		env = append(env, kv)
	}
	return env
}

type request struct {
	handle, id, platform, action, profile, visibility, video, title, description, proxy, shot string
	commit                                                                                    func(context.Context) error
}
type outcome struct{ state, link, shot, code string }

func invoke(ctx context.Context, root string, q request) (outcome, error) {
	dir := filepath.Join(root, "adapters", "publisher", "camoufox_browser")
	m, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return outcome{}, err
	}
	temp := filepath.Join(root, "temp")
	if err = os.MkdirAll(temp, 0700); err != nil {
		return outcome{}, err
	}
	work, err := os.MkdirTemp(temp, "publish-")
	if err != nil {
		return outcome{}, err
	}
	defer os.RemoveAll(work)
	r := runner.New(nil, nil, events.NewRedactor(q.proxy), slog.New(slog.NewTextHandler(io.Discard, nil))).WithToolchain(toolchain.Resolve(root))
	call := runner.Call{Manifest: m, AdapterDir: dir, Env: safeEnv(), Request: models.AdapterRequest{
		JobID: q.id, Stage: models.StagePublisher, SchemaVersion: "1.1", Workdir: work, DryRun: q.action == "probe",
	}}
	if !call.Request.DryRun {
		call.Request.Payload = map[string]any{"expected_handle": q.handle, "profile": q.profile, "action": q.action, "platform": q.platform, "visibility": q.visibility,
			"proxy": q.proxy, "video": q.video, "title": q.title, "description": q.description, "screenshot": q.shot}
	}
	var committed bool
	if q.commit != nil {
		call.BeforePublish = func(ctx context.Context) error {
			if committed {
				return errors.New("повторна спроба відправлення")
			}
			if err := q.commit(ctx); err != nil {
				return err
			}
			committed = true
			return os.WriteFile(filepath.Join(work, "approved"), []byte("ok"), 0600)
		}
	}
	out, err := r.Execute(ctx, call)
	var result outcome
	if out.Result != nil {
		data := out.Result.Data
		result.code, _ = data["error_code"].(string)
		result.code = browserCode(result.code)
		result.state, _ = data["status"].(string)
		result.link, _ = data["published_url"].(string)
		if q.action == "probe" {
			result.link, _ = data["version"].(string)
		}
	}
	if st, e := os.Lstat(q.shot); e == nil && st.Mode().IsRegular() && st.Size() > 0 {
		result.shot = q.shot
	}
	if err != nil || out.Result == nil || (q.action == "publish" && !committed) {
		return result, errors.New("Camoufox: ACTION_REQUIRED")
	}
	return result, nil
}

func browserCode(code string) string {
	switch code {
	case "AUTH_EXPIRED", "CAPTCHA", "LOCALE_MISMATCH", "SELECTOR_CHANGED", "PROXY_ERROR", "ACCOUNT_MISMATCH", "IDENTITY_UNVERIFIED", "ADAPTER_ERROR":
		return code
	}
	return "NEEDS_HUMAN"
}

func Probe(ctx context.Context, root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := invoke(ctx, root, request{id: "camoufox_check", action: "probe"})
	if err != nil || res.state != "OK" || res.link == "" {
		return "", errors.New("перевірте uv sync та python -m camoufox fetch у publisher/camoufox_browser")
	}
	return fmt.Sprintf("Camoufox %s · Playwright OK", res.link), nil
}
