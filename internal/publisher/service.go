package publisher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/diskguard"
	"farms/internal/models"
	"farms/internal/orchestrator"
)

type Service struct {
	Root, LockPath string
	Store          *db.Store
	Config         config.Config
	Bot            interface {
		Notify(context.Context, string, string, string)
	}
	execute func(context.Context, string, request) (outcome, error)
	// Refresh renews the evidence of a video whose sources got old while it waited for its hour.
	Refresh     db.Refresh
	executeADB  devices.ExecuteFunc
	metaFactory func(platform string) (metaClient, error)
	now         func() time.Time
}
type Options struct {
	Account, Publication, Visibility string
	DryRun                           bool
}
type Report struct{ Due, Published, Drafts, Blocked, MetaVisibilityBlocked int }

func (r Report) String() string {
	summary := fmt.Sprintf("до запуску %d, опубліковано %d, чернеток %d, зупинено %d", r.Due, r.Published, r.Drafts, r.Blocked)
	if r.MetaVisibilityBlocked > 0 {
		summary += fmt.Sprintf(" · Meta пропущено %d (потрібна публічна видимість)", r.MetaVisibilityBlocked)
	}
	return summary
}

func (s *Service) lock(ctx context.Context, dry bool) (func() error, error) {
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return nil, err
	}
	s.Root = root
	if s.now == nil {
		s.now = time.Now
	}
	if s.execute == nil {
		s.execute = invoke
	}
	lease, err := s.Store.AcquireStageLease(ctx, s.LockPath, db.StagePublish, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	if !dry {
		if err = s.space(ctx); err != nil {
			_ = lease.Release()
			return nil, err
		}
	}
	return lease.Release, nil
}

func (s Service) notify(ctx context.Context, key, msg string) {
	if s.Bot != nil {
		s.Bot.Notify(ctx, key, msg, "")
	}
}

func (s Service) space(ctx context.Context) error {
	err := diskguard.EnsureLocked(ctx, s.Store, s.Root, s.Config)
	if err != nil {
		s.notify(ctx, "disk", "Disk Guard: автопублікацію зупинено")
	}
	return err
}

func (s Service) makeRequest(a db.PublisherAccount, id, action string) (request, error) {
	wp := orchestrator.EffectiveWarmup(a.AccountStatus, a.WarmupStartedAt, a.WarmupDays, a.MaxPostsPerDay, s.now())
	if !models.IsValidSafeID(id) || !models.IsValidSafeID(a.ID) || a.Mode != "camoufox" || !wp.Allowed || a.BrandStatus != "ACTIVE" ||
		a.ProfileDir != "data/profiles/"+a.ID {
		return request{}, errors.New("потрібен активний акаунт Camoufox з ізольованим профілем")
	}
	if err := a.PublisherSettings.Validate(a.Platform); err != nil {
		return request{}, err
	}
	raw, err := proxy(s.Config, a)
	if err != nil {
		return request{}, err
	}
	profile := filepath.Join(s.Root, a.ProfileDir)
	shot := filepath.Join(s.Root, "logs", "publisher", id+"_"+s.now().UTC().Format("20060102_150405.000000000")+".png")
	for _, dir := range []string{profile, filepath.Dir(shot)} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return request{}, err
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil || !strings.EqualFold(resolved, dir) {
			return request{}, errors.New("небезпечний шлях профілю або логів")
		}
	}
	return request{handle: a.Handle, id: id, action: action, profile: profile, platform: a.Platform, proxy: raw, shot: shot, visibility: a.Visibility}, nil
}

func (s Service) Login(ctx context.Context, id string) error {
	release, err := s.lock(ctx, false)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()
	a, err := s.Store.PublisherAccount(ctx, id)
	if err != nil {
		return err
	}
	q, err := s.makeRequest(a, a.ID, "login")
	if err != nil {
		return err
	}
	res, err := s.execute(ctx, s.Root, q)
	if err != nil || res.state != "ACTIVE" {
		if err = s.Store.SetSession(context.WithoutCancel(ctx), id, "ACTION_REQUIRED", res.shot); err != nil {
			return err
		}
		return s.alert(ctx, id, res.shot, res.code)
	}
	return s.Store.SetSession(ctx, id, "ACTIVE", "")
}

func (s Service) alert(ctx context.Context, id, shot, code string) error {
	msg := "ACTION_REQUIRED · " + browserCode(code) + " · " + id + " · перевірте сесію і результат у Studio"
	if shot != "" {
		msg += " · " + shot
	}
	s.notify(ctx, "publisher:"+id, msg)
	return errors.New(msg)
}

func (s Service) Run(ctx context.Context, o Options) (Report, error) {
	var r Report
	release, err := s.lock(ctx, o.DryRun)
	if err != nil {
		return r, err
	}
	defer func() { _ = release() }()
	if o.Account != "" {
		a, err := s.Store.PublisherAccount(ctx, o.Account)
		isMeta := a.ExecutionMode == "official_api" && (a.Platform == "instagram" || a.Platform == "threads")
		if err != nil || (a.Mode != "camoufox" && a.Mode != "adb_android" && !isMeta) {
			return r, errors.New("акаунт автопублікації не знайдено")
		}
		if o.Visibility != "" && !isMeta && !db.ValidVisibility(a.Platform, o.Visibility) {
			return r, errors.New("несумісна видимість")
		}
	}
	if !o.DryRun {
		if err = s.Store.RecoverBrowser(ctx, s.now()); err != nil {
			return r, err
		}
		if err = s.Store.RecoverAndroid(ctx, s.now()); err != nil {
			return r, err
		}
	}
	// Single SQL JOIN: fetches only SCHEDULED / active Meta PUBLISHING rows with joined account metadata (zero N+1).
	items, err := s.Store.ListDueAutoPublications(ctx, o.Account, o.Publication)
	if err != nil {
		return r, err
	}
	if o.Visibility != "" {
		if !db.ValidVisibility("youtube", o.Visibility) && !db.ValidVisibility("tiktok", o.Visibility) && !db.ValidVisibility("instagram", o.Visibility) {
			return r, errors.New("невідома видимість")
		}
		for _, item := range items {
			p := item.Detail
			if item.Account.Mode != "meta_api" && !db.ValidVisibility(p.Platform, o.Visibility) {
				return r, errors.New("несумісна видимість, уточніть акаунт")
			}
		}
	}
	recentPosts, err := s.Store.RecentPublishedTimestamps(ctx, s.now().UTC().Add(-48*time.Hour))
	if err != nil {
		return r, err
	}
	lastPosts, err := s.Store.LastPublishedByAccount(ctx)
	if err != nil {
		return r, err
	}
	planned := map[string]int{}
	var problems []error
	for _, item := range items {
		p, a := item.Detail, item.Account
		if blocked, gErr := s.guard(ctx, p, o); blocked {
			r.Blocked++
			if gErr != nil {
				problems = append(problems, gErr)
			}
			continue
		}
		if a.Mode == "meta_api" && !metaPublic(o.Visibility, p.Visibility, a.Visibility) {
			r.Blocked++
			r.MetaVisibilityBlocked++
			if o.Publication != "" || o.Account != "" || o.Visibility == "" {
				problems = append(problems, fmt.Errorf("%s · Meta підтримує лише публічну видимість", p.ID))
			}
			continue
		}
		if p.NextRetryAt != nil && !(o.Publication != "" && a.Mode == "meta_api" && p.Status == "SCHEDULED") {
			retry, e := db.ParseTime(*p.NextRetryAt)
			if e != nil || retry.After(s.now()) {
				r.Blocked++
				continue
			}
		}
		if a.Mode == "meta_api" {
			if err = s.allowedWithCache(ctx, a, p.Publication, planned[a.ID], recentPosts[a.ID], lastPosts[a.ID]); err != nil {
				r.Blocked++
				if o.Publication != "" {
					return r, err
				}
				continue
			}
			if err = s.rights(ctx, p); err != nil {
				r.Blocked++
				problems = append(problems, fmt.Errorf("%s · %w", p.ID, err))
				continue
			}
			r.Due++
			if o.DryRun {
				planned[a.ID]++
				continue
			}
			state, mErr := s.publishMeta(ctx, a, p)
			if mErr != nil {
				r.Blocked++
				problems = append(problems, o.unlessChanged(mErr))
				continue
			}
			if state == "IN_PROGRESS" {
				planned[a.ID]++
			} else if state == "PUBLISHED" {
				r.Published++
				recentPosts[a.ID] = append(recentPosts[a.ID], s.now().UTC())
				lastPosts[a.ID] = s.now().UTC()
			}
			continue
		}

		vis := o.Visibility
		if vis == "" {
			vis = p.Visibility
		}
		if vis == "" {
			vis = a.Visibility
		}
		if !db.ValidVisibility(p.Platform, vis) {
			r.Blocked++
			problems = append(problems, fmt.Errorf("%s · несумісна видимість %q", a.ID, vis))
			continue
		}
		if err = s.allowedWithCache(ctx, a, p.Publication, planned[a.ID], recentPosts[a.ID], lastPosts[a.ID]); err != nil {
			r.Blocked++
			if o.Publication != "" {
				return r, err
			}
			continue
		}
		if a.Mode == "adb_android" {
			if err = s.deviceReady(ctx, a); err != nil {
				r.Blocked++
				if o.Publication != "" {
					return r, err
				}
				continue
			}
		} else {
			if _, err = proxy(s.Config, a); err != nil {
				r.Blocked++
				problems = append(problems, fmt.Errorf("%s · PROXY_ERROR · %w", a.ID, err))
				continue
			}
		}
		if err = s.rights(ctx, p); err != nil {
			r.Blocked++
			problems = append(problems, fmt.Errorf("%s · %w", p.ID, err))
			continue
		}
		r.Due++
		if o.DryRun {
			planned[a.ID]++
			continue
		}
		if err = s.space(ctx); err != nil {
			return r, err
		}
		var state string
		if a.Mode == "adb_android" {
			state, err = s.publishADB(ctx, a, p, vis)
		} else {
			state, err = s.publish(ctx, a, p, vis)
		}
		if err != nil {
			r.Blocked++
			problems = append(problems, o.unlessChanged(err))
			continue
		}
		recentPosts[a.ID] = append(recentPosts[a.ID], s.now().UTC())
		lastPosts[a.ID] = s.now().UTC()
		if state == "DRAFT_UPLOADED" {
			r.Drafts++
		} else {
			r.Published++
		}
	}
	if o.Publication != "" && r.Due == 0 && len(problems) == 0 {
		return r, errors.New("немає доступної публікації")
	}
	return r, errors.Join(problems...)
}

func (s Service) allowed(ctx context.Context, a db.PublisherAccount, p db.Publication, planned int) error {
	recent, err := s.Store.RecentPublishedTimestamps(ctx, s.now().UTC().Add(-48*time.Hour))
	if err != nil {
		return err
	}
	lastMap, err := s.Store.LastPublishedByAccount(ctx)
	if err != nil {
		return err
	}
	return s.allowedWithCache(ctx, a, p, planned, recent[a.ID], lastMap[a.ID])
}

func (s Service) allowedWithCache(ctx context.Context, a db.PublisherAccount, p db.Publication, planned int, recent []time.Time, lastPost time.Time) error {
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return err
	}
	now := s.now().In(loc)
	isMetaPolling := a.Mode == "meta_api" && p.Status == "PUBLISHING" && p.CommitPointReached == 1
	due, err := db.ParseTime(p.ScheduledAt)
	if !isMetaPolling && (err != nil || due.After(now) || p.CommitPointReached != 0) {
		return errors.New("час публікації ще не настав або потрібна перевірка")
	}
	if a.HealthStatus != "HEALTHY" && a.HealthStatus != "SHADOWBAN_SUSPECTED" {
		return errors.New("Shadowban Shield: автоматичну публікацію призупинено")
	}
	wp := orchestrator.EffectiveWarmup(a.AccountStatus, a.WarmupStartedAt, a.WarmupDays, a.MaxPostsPerDay, s.now())
	if !wp.Allowed || a.BrandStatus != "ACTIVE" || p.Platform != a.Platform || p.AccountID != a.ID {
		return errors.New("потрібен активний акаунт автопублікації")
	}
	if a.Mode != "meta_api" && ((a.Mode != "camoufox" && a.Mode != "adb_android") || a.Session != "ACTIVE") {
		return errors.New("потрібна активна сесія автопублікації")
	}
	if wp.ShouldGraduate {
		if gErr := s.Store.GraduateWarmupAccount(ctx, a.ID, s.now()); gErr == nil && a.Mode == "camoufox" && a.Session == "ACTIVE" {
			// Trigger publisher_pause (0003_publisher.sql) resets session_status to NEEDS_LOGIN on any
			// account_status change; preserve ACTIVE session when a camoufox account graduates warmup.
			_ = s.Store.SetSession(ctx, a.ID, "ACTIVE", "")
		}
	}
	if isMetaPolling {
		return nil // Finish already-created container even if posting window just closed.
	}
	if err := s.inWindow(ctx, a, now); err != nil {
		return err
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)
	postedToday := 0
	for _, ts := range recent {
		lt := ts.In(loc)
		if !lt.Before(dayStart) && lt.Before(dayEnd) {
			postedToday++
		}
	}
	if postedToday+planned >= wp.MaxPerDay {
		return errors.New("вичерпано денний ліміт")
	}
	if wp.MinGapDays > 1 && !lastPost.IsZero() {
		lastLocal := lastPost.In(loc)
		lastDay := time.Date(lastLocal.Year(), lastLocal.Month(), lastLocal.Day(), 0, 0, 0, 0, loc)
		if dayStart.Sub(lastDay) < time.Duration(wp.MinGapDays)*24*time.Hour {
			return errors.New("прогрів акаунта: 1 пост кожні 2 дні")
		}
	}
	return nil
}
