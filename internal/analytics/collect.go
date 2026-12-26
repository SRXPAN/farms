// Package analytics collects bounded public snapshots via the managed ingestion adapter.
package analytics

import (
	"context"
	"encoding/json"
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
	"farms/internal/diskguard"
	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/shield"
	"farms/internal/toolchain"
	"farms/internal/tracker"
)

var ErrIncomplete = errors.New("partial metrics")

type Collector struct {
	Root, Lock string
	Store      *db.Store
	Config     config.Config
	Bot        shield.Alerts
	fetch      func(context.Context, string, string) (map[string]any, error)
	fetchProxy func(context.Context, string, string, string) (map[string]any, error)
	next       time.Time
}

func (c *Collector) read(ctx context.Context, mode, raw, proxy string) (map[string]any, error) {
	if c.fetchProxy != nil {
		return c.fetchProxy(ctx, mode, raw, proxy)
	}
	if c.fetch != nil {
		return c.fetch(ctx, mode, raw)
	}
	if d := time.Until(c.next); d > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
	}
	defer func() { c.next = time.Now().Add(4 * time.Second) }()
	root, err := filepath.Abs(c.Root)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "adapters", "ingestion", "yt_dlp")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return nil, err
	}
	temp := filepath.Join(root, "temp")
	if err = os.MkdirAll(temp, 0700); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(temp, "metadata-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	r := runner.New(nil, nil, events.NewRedactor(c.Config.SecretValues()...), slog.New(slog.NewTextHandler(io.Discard, nil))).WithToolchain(toolchain.Resolve(root))
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := r.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Env: config.AdapterEnv(), Request: models.AdapterRequest{
		JobID: "read_" + mode, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: work, Payload: map[string]any{"mode": mode, "url": raw, "proxy": proxy}}})
	if err != nil || out.Result == nil {
		return nil, errors.New("yt-dlp: metadata unavailable")
	}
	return out.Result.Data, nil
}

func parse(data map[string]any) (db.Metric, error) {
	var v struct {
		Views    *int64 `json:"view_count"`
		Likes    *int64 `json:"like_count"`
		Comments *int64 `json:"comment_count"`
	}
	b, err := json.Marshal(data)
	if err != nil || json.Unmarshal(b, &v) != nil || v.Views == nil || *v.Views < 0 || v.Likes != nil && *v.Likes < 0 || v.Comments != nil && *v.Comments < 0 {
		return db.Metric{}, errors.New("missing or invalid views")
	}
	return db.Metric{Views: v.Views, Likes: v.Likes, Comments: v.Comments}, nil
}

func publicURL(raw, platform string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Scheme != "https" || u.Port() != "" {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return platform == "youtube" && (host == "youtube.com" || host == "youtu.be" || host == "m.youtube.com") || platform == "tiktok" && host == "tiktok.com"
}

func (c *Collector) guard(ctx context.Context) (*db.StageLease, error) {
	lease, err := c.Store.AcquireStageLease(ctx, c.Lock, db.StageCollect, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	if err = diskguard.EnsureLocked(ctx, c.Store, c.Root, c.Config); err != nil {
		_ = lease.Release()
		if c.Bot != nil {
			c.Bot.Notify(ctx, "disk", "Disk Guard · аналітику призупинено", "")
		}
		return nil, err
	}
	return lease, nil
}

func (c *Collector) trackOutage(ctx context.Context, failed bool, count int) {
	if !failed {
		_ = c.Store.SetRuntimeState(ctx, "collector_consecutive_failures", "0", time.Now())
		return
	}
	if count > 0 {
		_ = c.Store.SetRuntimeState(ctx, "collector_consecutive_failures", "0", time.Now())
		return
	}
	raw, _, _ := c.Store.GetRuntimeState(ctx, "collector_consecutive_failures")
	n, _ := strconv.Atoi(strings.TrimSpace(raw))
	n++
	_ = c.Store.SetRuntimeState(ctx, "collector_consecutive_failures", strconv.Itoa(n), time.Now())
	if n >= 3 && c.Bot != nil {
		c.Bot.Notify(ctx, "collector", fmt.Sprintf("Колектор метрик падає %d циклів поспіль (0 успішних зборів)", n), "")
	}
}

func (c *Collector) Collect(ctx context.Context) (int, error) {
	g, err := c.Config.Growth()
	if err != nil {
		return 0, err
	}
	lock, err := c.guard(ctx)
	if err != nil {
		return 0, err
	}
	defer lock.Release()
	targets, err := c.Store.MetricTargets(ctx, time.Now())
	if err != nil {
		return 0, err
	}
	count := 0
	checked := make(map[string]bool)
	var problems []error
	tracking, trackErr := tracker.New(c.Config)
	if trackErr == nil {
		trackErr = tracking.Sync(ctx, c.Store)
	}
	if trackErr != nil {
		problems = append(problems, trackErr)
	}
	failures := map[string]int{}
	for _, p := range targets {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		if failures[p.Account] >= 3 {
			continue
		}
		proxy, err := c.Config.Proxy(p.ProxyKey)
		var m db.Metric
		if err == nil && publicURL(p.URL, p.Platform) {
			var data map[string]any
			data, err = c.read(ctx, "metrics", p.URL, proxy)
			if err == nil {
				m, err = parse(data)
			}
		}
		if err != nil || m.Views == nil {
			failures[p.Account]++
			problems = append(problems, fmt.Errorf("%s · немає метрик", p.ID))
			if err := c.Store.DeferCollection(ctx, p.ID, p.Failures, false, time.Now()); err != nil {
				return count, err
			}
			continue
		}
		if err = c.Store.SaveMetric(ctx, p.ID, m, nil, time.Now()); err != nil {
			problems = append(problems, fmt.Errorf("%s · запис метрик не вдався", p.ID))
			continue
		}
		count++
		// A slow or failed request for the next video must not delay a pause.
		if err = shield.Check(ctx, c.Store, c.Bot, p.Account, g.MinViews, time.Now()); err != nil {
			return count, err
		}
		checked[p.Account] = true
	}
	accounts, err := c.Store.Health(ctx, "")
	if err != nil {
		return count, err
	}
	for _, a := range accounts {
		if checked[a.ID] || failures[a.ID] > 0 {
			continue
		}
		if err = shield.Check(ctx, c.Store, c.Bot, a.ID, g.MinViews, time.Now()); err != nil {
			return count, err
		}
	}
	if len(problems) > 0 {
		c.trackOutage(ctx, true, count)
		return count, errors.Join(append(problems, ErrIncomplete)...)
	}
	c.trackOutage(ctx, false, count)
	return count, nil
}

func (c *Collector) Poll(ctx context.Context) error { return c.poll(ctx, false) }

// PollNow ignores the interval but preserves the inter-request delay and batch limit.
func (c *Collector) PollNow(ctx context.Context) error { return c.poll(ctx, true) }

func (c *Collector) poll(ctx context.Context, manual bool) error {
	lock, err := c.guard(ctx)
	if err != nil {
		return err
	}
	defer lock.Release()
	channels, err := c.Store.Channels(ctx)
	if err != nil {
		return err
	}
	var problems []error
	checked := 0
	for _, ch := range channels {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		last, _ := db.ParseTime(ch.Last)
		retry, _ := db.ParseTime(ch.RetryAt)
		if ch.Status != "ACTIVE" || !manual && (ch.Minutes == 0 || retry.After(time.Now()) || time.Since(last) < time.Duration(ch.Minutes)*time.Minute) {
			continue
		}
		if checked >= 5 {
			break
		}
		checked++
		var data map[string]any
		var readErr error
		if publicURL(ch.URL, ch.Platform) {
			data, readErr = c.read(ctx, "channel", ch.URL, "")
		}
		videos, valid := data["videos"].([]any)
		if valid && readErr == nil {
			for _, item := range videos {
				raw, _ := item.(string)
				if !publicURL(raw, ch.Platform) {
					valid = false
					continue
				}
				if _, _, e := c.Store.AddChannelSource(ctx, raw, ch, time.Now()); e != nil {
					valid = false
				}
			}
		}
		if !valid || readErr != nil {
			problems = append(problems, fmt.Errorf("%s: poll failed", ch.ID))
			err = c.Store.DeferCollection(ctx, ch.ID, ch.Failures, true, time.Now())
		} else {
			err = c.Store.MarkPoll(ctx, ch.ID, time.Now())
		}
		if err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}
