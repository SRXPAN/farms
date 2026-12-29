package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/pipeline"
)

// Planning by hand touches only the videos that are named in the request: one of them from its card, or a chosen
// list. There is no request that plans everything that is ready.
const maxChosenVideos = 50

func (s *Server) scheduleRoutes() {
	s.mux.HandleFunc("POST /api/schedule/options", s.scheduleOptions)
	s.mux.HandleFunc("POST /api/schedule", s.scheduleChosen)
}

type scheduleChannel struct {
	AccountID    string   `json:"account_id"`
	Platform     string   `json:"platform"`
	Handle       string   `json:"handle"`
	Mode         string   `json:"publish_mode"`
	Visibility   string   `json:"visibility"`   // empty: a person chooses it while uploading the package
	Visibilities []string `json:"visibilities"` // what this way of publishing can do
	Window       string   `json:"window"`
	Local        string   `json:"local"` // the offered time in the zone of the channel
	Blocked      string   `json:"blocked,omitempty"`
	Planned      string   `json:"planned,omitempty"` // when its post goes out, in the same zone
}

type scheduleVideo struct {
	VariantID string            `json:"variant_id"`
	BrandID   string            `json:"brand_id"`
	BrandName string            `json:"brand_name"`
	Revision  string            `json:"revision"`
	Timezone  string            `json:"timezone"`
	Blocked   string            `json:"blocked,omitempty"`
	Channels  []scheduleChannel `json:"channels"`
}

var errNothingChosen = errors.New("не вибрано жодного відео")

func (s *Server) scheduleOptions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"variant_ids"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	ids := []string{}
	for _, id := range body.IDs {
		if !models.IsValidSafeID(id) {
			invalid(w)
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxChosenVideos {
		writeErr(w, http.StatusBadRequest, chosenError(len(ids)))
		return
	}
	posts, err := s.opts.Store.LivePosts(r.Context(), ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати розклад"))
		return
	}
	slots, out := map[string]*db.ChannelSlots{}, []scheduleVideo{}
	for _, id := range ids {
		v, err := s.scheduleVideo(r.Context(), id, posts[id], slots)
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"videos": out})
}

func chosenError(n int) error {
	if n == 0 {
		return errNothingChosen
	}
	return errors.New("за один раз можна запланувати до " + strconv.Itoa(maxChosenVideos) + " відео")
}

// scheduleVideo offers a time in every channel of the video. slots remembers what was offered before, so the
// videos of one list do not get the same place.
func (s *Server) scheduleVideo(ctx context.Context, id string, posts map[string]db.TakenSlot, slots map[string]*db.ChannelSlots) (scheduleVideo, error) {
	v, err := s.opts.Store.GetVariantView(ctx, id)
	if err != nil {
		return scheduleVideo{}, errors.New("відео не знайдено, оновіть список")
	}
	brand, err := s.opts.Store.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return scheduleVideo{}, errors.New("бренд відео не знайдено")
	}
	out := scheduleVideo{VariantID: id, BrandID: brand.ID, BrandName: brand.Name, Revision: v.UpdatedAt, Timezone: channelZone(brand.TargetTimezone).String(), Channels: []scheduleChannel{}}
	if v.Status != "READY" || v.StoryboardHold || deref(v.VideoPath) == "" {
		out.Blocked = "спершу перегляньте й схваліть це відео"
	}
	accounts, err := s.opts.Store.PublisherAccounts(ctx, v.BrandID)
	if err != nil {
		return out, errors.New("не вдалося прочитати канали")
	}
	allowed, err := s.opts.Store.GeoDestinations(ctx, id)
	if err != nil {
		return out, errors.New("не вдалося перевірити регіон каналу")
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return out, err
	}
	now := time.Now().UTC()
	for _, a := range accounts {
		ch := scheduleChannel{AccountID: a.ID, Platform: a.Platform, Handle: a.Handle, Mode: publishMode(a), Visibilities: visibilitiesOf(a), Window: a.PostingWindowStart + "–" + a.PostingWindowEnd}
		if len(ch.Visibilities) > 0 {
			if ch.Visibility = a.Visibility; !slices.Contains(ch.Visibilities, ch.Visibility) {
				ch.Visibility = ch.Visibilities[0]
			}
		}
		c := slots[a.ID]
		if c == nil {
			read, err := s.opts.Store.ChannelSlots(ctx, a.ID)
			if err != nil {
				return out, errors.New("не вдалося прочитати розклад каналу")
			}
			c, slots[a.ID] = &read, &read
		}
		if post, ok := posts[a.ID]; ok && post.Stopped() {
			ch.Blocked = db.ErrMaybeOnline.Error()
		} else if ok {
			ch.Blocked, ch.Planned = db.ErrAlreadyScheduled.Error(), post.At.In(channelZone(c.Timezone)).Format(wallLayout)
		} else if ch.Blocked = channelBlock(a, allowed); ch.Blocked == "" {
			at, err := c.Free(orchestrator.ScheduleInput{JitterMin: cfg.JitterMinMinutes, JitterMax: cfg.JitterMaxMinutes}, now)
			if err != nil {
				ch.Blocked = err.Error()
			} else {
				ch.Local = at.In(channelZone(c.Timezone)).Format(wallLayout)
				if out.Blocked == "" {
					c.Taken = append(c.Taken, db.TakenSlot{Status: "SCHEDULED", At: at})
				}
			}
		}
		out.Channels = append(out.Channels, ch)
	}
	return out, nil
}

func publishMode(a db.PublisherAccount) string {
	if a.Mode == "camoufox" || a.Mode == "adb_android" {
		return a.Mode
	}
	if a.ExecutionMode == "official_api" {
		return "official_api"
	}
	return "manual_outbox"
}

// visibilitiesOf is empty for a package a person uploads: the platform asks for it there.
func visibilitiesOf(a db.PublisherAccount) []string {
	switch publishMode(a) {
	case "manual_outbox":
		return []string{}
	case "official_api":
		return []string{"public"}
	}
	out := []string{}
	for _, v := range []string{"private", "unlisted", "draft", "public"} {
		if db.ValidVisibility(a.Platform, v) {
			out = append(out, v)
		}
	}
	return out
}

// channelBlock tells why this channel cannot take the video whatever the time is.
func channelBlock(a db.PublisherAccount, allowed []string) string {
	if !slices.Contains(allowed, a.ID) {
		return "цей канал не підходить для ролика: перевірте стан каналу, регіон і формат"
	}
	if publishMode(a) == "official_api" && a.Visibility != "public" {
		return "Meta публікує лише публічно: змініть видимість у налаштуваннях каналу"
	}
	return ""
}

type scheduleItem struct {
	VariantID  string `json:"variant_id"`
	Revision   string `json:"revision"`
	AccountID  string `json:"account_id"`
	Local      string `json:"local"`
	Visibility string `json:"visibility"`
}

type scheduleResult struct {
	VariantID     string `json:"variant_id"`
	AccountID     string `json:"account_id"`
	PublicationID string `json:"publication_id,omitempty"`
	ScheduledAt   string `json:"scheduled_at,omitempty"`
	Timezone      string `json:"timezone,omitempty"`
	Repeated      bool   `json:"repeated,omitempty"` // the same choice was sent twice
	Error         string `json:"error,omitempty"`
	manual        bool
}

// scheduleChosen gives every named video the named time in the named channel. One refusal does not stop the others.
func (s *Server) scheduleChosen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []scheduleItem `json:"items"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	if len(body.Items) == 0 || len(body.Items) > maxChosenVideos*4 {
		writeErr(w, http.StatusBadRequest, chosenError(len(body.Items)))
		return
	}
	for _, it := range body.Items {
		if !models.IsValidSafeID(it.VariantID) || !models.IsValidSafeID(it.AccountID) || it.Revision == "" || it.Local == "" {
			writeErr(w, http.StatusBadRequest, errors.New("для кожного відео вкажіть редакцію, канал і час"))
			return
		}
	}
	done, failed, packages := []scheduleResult{}, []scheduleResult{}, []string{}
	for _, it := range body.Items {
		res, err := s.scheduleOne(r.Context(), it)
		if err != nil {
			res.Error = err.Error()
			failed = append(failed, res)
			continue
		}
		if done = append(done, res); res.manual && !res.Repeated {
			packages = append(packages, res.PublicationID)
		}
	}
	if len(done) == 0 {
		writeJSON(w, http.StatusConflict, map[string]any{"error": failed[0].Error, "scheduled": done, "failed": failed})
		return
	}
	s.feed.add("info", "Заплановано публікацій: "+strconv.Itoa(len(done)))
	exported, note := s.exportPosts(r.Context(), packages)
	writeJSON(w, http.StatusOK, map[string]any{"scheduled": done, "failed": failed, "packages": exported, "package_note": note})
}

func (s *Server) scheduleOne(ctx context.Context, it scheduleItem) (scheduleResult, error) {
	res := scheduleResult{VariantID: it.VariantID, AccountID: it.AccountID}
	v, err := s.opts.Store.GetVariantView(ctx, it.VariantID)
	if err != nil {
		return res, errors.New("відео не знайдено")
	}
	accounts, err := s.opts.Store.PublisherAccounts(ctx, v.BrandID)
	if err != nil {
		return res, errors.New("не вдалося прочитати канали")
	}
	at := slices.IndexFunc(accounts, func(a db.PublisherAccount) bool { return a.ID == it.AccountID })
	if at < 0 {
		return res, errors.New("цей канал належить іншому бренду")
	}
	acc := accounts[at]
	if v.UpdatedAt != it.Revision {
		return res, db.ErrChoiceStale
	}
	if shown := visibilitiesOf(acc); len(shown) == 0 {
		it.Visibility = ""
	} else if !slices.Contains(shown, it.Visibility) {
		return res, errors.New("виберіть видимість публікації")
	}
	brand, err := s.opts.Store.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return res, errors.New("бренд відео не знайдено")
	}
	when, err := channelTime(it.Local, brand.TargetTimezone)
	if err != nil {
		return res, err
	}
	allowed, err := s.opts.Store.GeoDestinations(ctx, it.VariantID)
	if err != nil {
		return res, errors.New("не вдалося перевірити регіон каналу")
	}
	if why := channelBlock(acc, allowed); why != "" {
		return res, errors.New(why)
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return res, err
	}
	post, err := pipeline.PostFor(ctx, cfg, s.opts.Store, v.Variant, acc)
	if err != nil {
		return res, err
	}
	now := time.Now().UTC()
	post.ScheduledAt = db.FormatTime(when)
	var refused error
	post, res.Repeated, err = s.opts.Store.ScheduleChosen(ctx, post, it.Visibility, v.Variant, func(c db.ChannelSlots) error {
		refused = c.Problem(when, now, "")
		return refused
	}, now)
	if err != nil {
		if refused != nil || errors.Is(err, db.ErrChoiceStale) || errors.Is(err, db.ErrAlreadyScheduled) || errors.Is(err, db.ErrMaybeOnline) {
			return res, err
		}
		s.opts.Logger.Warn("планування відео", "variant_id", it.VariantID, "err", err)
		return res, errors.New("не вдалося записати публікацію, спробуйте ще раз")
	}
	res.PublicationID, res.ScheduledAt, res.Timezone, res.manual = post.ID, post.ScheduledAt, channelZone(brand.TargetTimezone).String(), publishMode(acc) == "manual_outbox"
	return res, nil
}

// exportPosts prepares the folders for a manual upload. A busy farm does it at the end of its present work.
func (s *Server) exportPosts(ctx context.Context, ids []string) (int, string) {
	if len(ids) == 0 {
		return 0, ""
	}
	const later = "Папку з файлами програма підготує після поточної роботи"
	if s.run.isRunning() {
		return 0, later
	}
	lock, err := db.AcquireDaemonLock(s.opts.LockPath)
	if err != nil {
		return 0, later
	}
	defer lock.Release()
	cfg, err := s.loadConfig()
	if err != nil {
		return 0, err.Error()
	}
	res, err := pipeline.ExportPosts(ctx, s.opts.Root, cfg, s.opts.Store, s.opts.Logger, ids)
	if err != nil {
		return 0, "Папку з файлами ще не підготовлено: " + err.Error()
	}
	defer s.bot.Changes(ctx, s.opts.Store, time.Now())
	for _, text := range res.Errors {
		s.feed.add("warn", text)
	}
	if res.Failed+res.Held > 0 {
		return res.Exported, "Не всі папки підготовлено, причина є в журналі"
	}
	return res.Exported, ""
}
