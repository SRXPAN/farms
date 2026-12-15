package publisher

import (
	"context"

	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/diskguard"
	"farms/internal/models"
)

type Service struct {
	Root, LockPath string
	Store          *db.Store
	Config         config.Config
	Bot            interface {
		Notify(context.Context, string, string, string)
	}
	execute    func(context.Context, string, request) (outcome, error)
	executeADB devices.ExecuteFunc
	now        func() time.Time
}
type Options struct {
	Account, Publication, Visibility string
	DryRun                           bool
}
type Report struct{ Due, Published, Drafts, Blocked int }

func (r Report) String() string {
	return fmt.Sprintf("до запуску %d, опубліковано %d, чернеток %d, зупинено %d", r.Due, r.Published, r.Drafts, r.Blocked)
}

func (s *Service) lock(ctx context.Context, dry bool) (*db.DaemonLock, error) {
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
	lock, err := db.AcquireDaemonLock(s.LockPath)
	if err != nil {
		return nil, err
	}
	if !dry {
		if err = s.space(ctx); err != nil {
			lock.Release()
			return nil, err
		}
	}
	return lock, nil
}

func (s Service) notify(ctx context.Context, key, msg string) {
	if s.Bot != nil {
		s.Bot.Notify(ctx, key, msg, "")
	}
}

func (s Service) space(ctx context.Context) error {
	err := diskguard.EnsureLocked(ctx, s.Store, s.Root, s.Config)
	if err != nil {
		s.notify(ctx, "disk", "Disk Guard: Camoufox зупинено")
	}
	return err
}

func (s Service) makeRequest(a db.PublisherAccount, id, action string) (request, error) {
	if !models.IsValidSafeID(id) || !models.IsValidSafeID(a.ID) || a.Mode != "camoufox" || a.AccountStatus != "ACTIVE" || a.BrandStatus != "ACTIVE" ||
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
	lock, err := s.lock(ctx, false)
	if err != nil {
		return err
	}
	defer lock.Release()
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
	lock, err := s.lock(ctx, o.DryRun)
	if err != nil {
		return r, err
	}
	defer lock.Release()
	if o.Account != "" {
		a, err := s.Store.PublisherAccount(ctx, o.Account)
		if err != nil || (a.Mode != "camoufox" && a.Mode != "adb_android") {
			return r, errors.New("акаунт автопублікації не знайдено")
		}
		if o.Visibility != "" && !db.ValidVisibility(a.Platform, o.Visibility) {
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
	pubs, err := s.Store.ListBrowserPublications(ctx, "")
	if err != nil {
		return r, err
	}
	androidPubs, err := s.Store.ListAndroidPublications(ctx, "")
	if err != nil {
		return r, err
	}
	pubs = append(pubs, androidPubs...)
	slices.SortFunc(pubs, func(a, b db.PublicationDetail) int {
		if c := strings.Compare(a.ScheduledAt, b.ScheduledAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	if o.Visibility != "" {
		if !db.ValidVisibility("youtube", o.Visibility) && !db.ValidVisibility("tiktok", o.Visibility) && !db.ValidVisibility("instagram", o.Visibility) {
			return r, errors.New("невідома видимість")
		}
		for _, p := range pubs {
			if p.Status == "SCHEDULED" && (o.Account == "" || p.AccountID == o.Account) && (o.Publication == "" || p.ID == o.Publication) && !db.ValidVisibility(p.Platform, o.Visibility) {
				return r, errors.New("несумісна видимість, уточніть акаунт")
			}
		}
	}
	planned := map[string]int{}
	var problems []error
	for _, p := range pubs {
		if o.Account != "" && p.AccountID != o.Account || o.Publication != "" && o.Publication != p.ID {
			continue
		}
		if p.Status != "SCHEDULED" && !(p.Status == "EXPORTED" && o.Publication == p.ID) {
			continue
		}
		if p.NextRetryAt != nil {
			retry, e := db.ParseTime(*p.NextRetryAt)
			if e != nil || retry.After(s.now()) {
				r.Blocked++
				continue
			}
		}
		a, err := s.Store.PublisherAccount(ctx, p.AccountID)
		if err != nil {
			return r, err
		}
		vis := o.Visibility
		if vis == "" {
			vis = p.Visibility
		}
		if vis == "" {
			vis = a.Visibility
		}
		if !db.ValidVisibility(p.Platform, vis) {
			return r, errors.New("несумісна видимість")
		}
		if err = s.allowed(ctx, a, p.Publication, planned[a.ID]); err != nil {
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
		if err = audioassets.Check(s.Root, p.RenderManifest); err != nil {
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
			problems = append(problems, err)
			continue
		}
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
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return err
	}
	now := s.now().In(loc)
	due, err := db.ParseTime(p.ScheduledAt)
	if err != nil || due.After(now) || p.CommitPointReached != 0 {
		return errors.New("час публікації ще не настав або потрібна перевірка")
	}
	if a.HealthStatus != "HEALTHY" && a.HealthStatus != "SHADOWBAN_SUSPECTED" {
		return errors.New("Shadowban Shield: автоматичну публікацію призупинено")
	}
	if (a.Mode != "camoufox" && a.Mode != "adb_android") || a.Session != "ACTIVE" || a.AccountStatus != "ACTIVE" || a.BrandStatus != "ACTIVE" || p.Platform != a.Platform || p.AccountID != a.ID {
		return errors.New("потрібна активна сесія автопублікації")
	}
	clock := now.Format("15:04")
	if clock < a.PostingWindowStart || clock >= a.PostingWindowEnd {
		return errors.New("поза вікном публікації")
	}
	n, err := s.Store.PostedToday(ctx, a.ID, now)
	if err != nil {
		return err
	}
	if n+planned >= a.MaxPostsPerDay {
		return errors.New("вичерпано денний ліміт")
	}
	return nil
}
