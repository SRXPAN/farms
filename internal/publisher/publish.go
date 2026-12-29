package publisher

import (
	"context"
	"encoding/json"
	"errors"

	"os"
	"path/filepath"
	"regexp"
	"strings"

	"farms/internal/audioassets"
	"farms/internal/db"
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
	video, err := s.videoOf(p)
	if err != nil {
		return uploadContent{}, err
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

// unlessChanged drops the word about a post that a person moved during the pass: nothing is wrong, it waits for its new time.
func (o Options) unlessChanged(err error) error {
	if o.Publication == "" && errors.Is(err, db.ErrPlanChanged) {
		return nil
	}
	return err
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
	if err != nil {
		return "", err
	}
	if !claimed {
		return "", db.ErrPlanChanged
	}
	q.commit = func(ctx context.Context) error { return s.lastLook(ctx, a.ID, p, content.video) }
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

// lastLook repeats right before the button of the platform what was true before the upload, because an upload takes minutes:
// the channel may publish, the rights and the approval stand, and the file on the disk is still the approved one.
func (s Service) lastLook(ctx context.Context, account string, p db.PublicationDetail, video string) error {
	current, err := s.Store.PublisherAccount(ctx, account)
	if err != nil {
		return err
	}
	if err = s.allowed(ctx, current, p.Publication, 0); err != nil {
		return err
	}
	if err = audioassets.Check(s.Root, p.RenderManifest, p.Platform); err != nil {
		return err
	}
	if err = s.Store.CheckDelivery(ctx, db.Delivery{VariantID: p.VariantID, VideoPath: video, Platform: p.Platform}, s.now()); err != nil {
		return err
	}
	return s.Store.MarkPublicationCommitPoint(ctx, p.ID, s.now())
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
