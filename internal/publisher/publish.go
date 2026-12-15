package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"farms/internal/db"
	"farms/internal/outbox"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var links = map[string]*regexp.Regexp{
	"youtube": regexp.MustCompile("^https://www[.]youtube[.]com/shorts/[A-Za-z0-9_-]{11}$"),
	"tiktok":  regexp.MustCompile("^https://www[.]tiktok[.]com/@[A-Za-z0-9_.]+/video/[0-9]+$"),
}

type uploadContent struct {
	video, title, description string
}

func (s Service) prepareContent(ctx context.Context, a db.PublisherAccount, p db.PublicationDetail) (uploadContent, error) {
	variant, err := s.Store.GetVariantView(ctx, p.VariantID)
	if err != nil || variant.Status != "READY" || variant.BrandID != a.BrandID {
		return uploadContent{}, errors.New("варіант не готовий")
	}
	video := p.VideoPath
	if p.Status == "EXPORTED" {
		dir, _, _, err := outbox.PackageDir(s.Root, p)
		if err != nil {
			return uploadContent{}, err
		}
		video = filepath.Join(dir, "video.mp4")
	}
	if !filepath.IsAbs(video) {
		video = filepath.Join(s.Root, video)
	}
	if !validVideo(s.Root, video) {
		return uploadContent{}, errors.New("перевірте mp4 у temp або outbox")
	}
	var script struct {
		Hook string   `json:"hook_text"`
		Tags []string `json:"hashtags"`
	}
	_ = json.Unmarshal([]byte(variant.ScriptJSON), &script)
	title := strings.TrimSpace(script.Hook)
	if title == "" {
		title = strings.TrimSpace(p.CaptionText)
	}
	if title == "" {
		title = p.BrandName
	}
	description := strings.TrimSpace(p.CaptionText + " " + strings.Join(script.Tags, " "))
	if p.Platform == "tiktok" && !strings.HasPrefix(description, title) {
		description = strings.TrimSpace(title + " " + description)
	}
	return uploadContent{video: video, title: title, description: description}, nil
}

func (s Service) publish(ctx context.Context, a db.PublisherAccount, p db.PublicationDetail, vis string) (string, error) {
	q, err := s.makeRequest(a, p.ID, "publish")
	if err != nil {
		return "", err
	}
	content, err := s.prepareContent(ctx, a, p)
	if err != nil {
		return "", err
	}
	q.visibility = vis
	q.video = content.video
	q.title = content.title
	q.description = content.description
	claimed, err := s.Store.ClaimDelivery(ctx, p.Publication, vis, "browser-"+p.ID, s.now())
	if err != nil || !claimed {
		return "", errors.New("публікація вже зайнята або чекає повтору")
	}
	q.commit = func(ctx context.Context) error {
		current, err := s.Store.PublisherAccount(ctx, a.ID)
		if err != nil {
			return err
		}
		if err = s.allowed(ctx, current, p.Publication, 0); err != nil {
			return err
		}
		return s.Store.MarkPublicationCommitPoint(ctx, p.ID, s.now())
	}
	result, runErr := s.execute(ctx, s.Root, q)
	_, urlErr := db.PostURL(p.Platform, a.Handle, result.link)
	ok := urlErr == nil && result.state == "PUBLISHED" && vis != "draft" && links[p.Platform].MatchString(result.link)
	if runErr != nil || (!ok && !(vis == "draft" && result.state == "DRAFT_UPLOADED" && result.link == "")) {
		result.state = "ACTION_REQUIRED"
		result.link = ""
	}
	if err = s.Store.FinishBrowser(context.WithoutCancel(ctx), p.ID, a.ID, result.state, result.link, result.shot, vis, browserCode(result.code), s.now()); err != nil {
		return "", err
	}
	if result.state == "ACTION_REQUIRED" {
		return "", s.alert(ctx, a.ID, result.shot, result.code)
	}
	s.notify(ctx, "posted:"+p.ID, result.state+" · "+a.ID+" · "+p.ID+" "+result.link)
	return result.state, nil
}

func validVideo(root, path string) bool {
	full, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(filepath.Ext(full), ".mp4") {
		return false
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	for _, base := range []string{"temp", "outbox"} {
		if rel, e := filepath.Rel(filepath.Join(root, base), full); e == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}
