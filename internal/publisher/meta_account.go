package publisher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/meta"
	"farms/internal/models"
)

// ErrOtherAccount stops the queue of a channel after another account has been connected.
var ErrOtherAccount = errors.New("підключено інший акаунт")

// ownAccount makes sure that the connected account belongs to the channel. The same name is enough, any other name needs
// the word of the owner in «Підключення».
func (s Service) ownAccount(ctx context.Context, a db.PublisherAccount, client metaClient) error {
	tie, err := s.Store.MetaChannel(ctx, a.Platform)
	if err != nil {
		return err
	}
	if tie.Account == a.ID && tie.User == client.User() {
		return nil
	}
	name, err := client.Username(ctx)
	if err != nil {
		return err
	}
	if !SameHandle(name, a.Handle) {
		return fmt.Errorf("%w: @%s замість %s. Перевірте його в «Налаштування → Підключення»", ErrOtherAccount, name, a.Handle)
	}
	return s.Store.TieMetaChannel(ctx, a.Platform, db.MetaChannel{Account: a.ID, User: client.User()}, s.now())
}

// SameHandle compares the names of an account the way the platforms do.
func SameHandle(a, b string) bool {
	clean := func(v string) string { return strings.TrimPrefix(strings.TrimSpace(v), "@") }
	return clean(a) != "" && strings.EqualFold(clean(a), clean(b))
}

// handOver gives the video to the platform. Nothing is visible to viewers yet.
func (s Service) handOver(ctx context.Context, client metaClient, a db.PublisherAccount, p db.PublicationDetail) (string, error) {
	address, err := s.metaVideoURL(p)
	if err != nil {
		return "", err
	}
	if err = s.ownAccount(ctx, a, client); err != nil {
		return "", err
	}
	file := p.VideoPath
	if !filepath.IsAbs(file) {
		file = filepath.Join(s.Root, file)
	}
	var size int64
	if st, err := os.Stat(file); err == nil {
		size = st.Size()
	}
	if err = s.place(p.ID, file); err != nil {
		return "", err
	}
	if err = client.Reach(ctx, address, size); err != nil {
		return "", err
	}
	id, err := client.Create(ctx, address, strings.TrimSpace(p.CaptionText))
	if err != nil {
		return "", fmt.Errorf("Meta Create: %w", err)
	}
	return id, nil
}

// place copies the video into the folder of the storage when the owner has named it. Without the folder the owner does it.
func (s Service) place(id, file string) error {
	base := s.Config.Value("META_MEDIA_DIR")
	if base == "" {
		return nil
	}
	fault := errors.New("не вдалося покласти відео в папку сховища. Перевірте її в «Налаштування → Підключення»")
	if st, err := os.Stat(base); err != nil || !st.IsDir() || !validVideo(s.Root, file) {
		return fault
	}
	dir := filepath.Join(base, id)
	if os.MkdirAll(dir, 0o755) != nil || copyFile(file, filepath.Join(dir, "video.mp4")) != nil {
		return fault
	}
	return nil
}

// clear takes the video back once the platform has published it.
func (s Service) clear(id string) {
	base := s.Config.Value("META_MEDIA_DIR")
	if base == "" || !models.IsValidSafeID(id) {
		return
	}
	_ = os.Remove(filepath.Join(base, id, "video.mp4"))
	_ = os.Remove(filepath.Join(base, id)) // only when nothing else is inside
}

func copyFile(from, to string) error {
	if a, err := os.Stat(from); err == nil {
		if b, err := os.Stat(to); err == nil && a.Size() == b.Size() && !b.ModTime().Before(a.ModTime()) {
			return nil
		}
	}
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	part := to + ".part"
	dst, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	err = errors.Join(err, dst.Sync(), dst.Close())
	if err == nil {
		err = os.Rename(part, to)
	}
	if err != nil {
		_ = os.Remove(part)
	}
	return err
}

// hold keeps the post in the queue, writes the reason next to it and tells the owner when the farm cannot fix it alone.
func (s Service) hold(ctx context.Context, a db.PublisherAccount, p db.PublicationDetail, err error) error {
	wait := 10 * time.Minute
	if errors.Is(err, meta.ErrLimit) {
		wait = time.Hour
	}
	saved := s.Store.HoldMeta(context.WithoutCancel(ctx), p.ID, strings.TrimPrefix(err.Error(), "Meta Create: "), s.now().Add(wait), s.now())
	for _, urgent := range []error{ErrOtherAccount, meta.ErrKey, meta.ErrDenied, meta.ErrNoVideo, meta.ErrOldVideo} {
		if errors.Is(err, urgent) {
			s.notify(ctx, "publisher:"+a.ID, "ACTION_REQUIRED · "+a.Handle+" · "+err.Error())
			break
		}
	}
	return errors.Join(fmt.Errorf("%s · %w", p.ID, err), saved)
}
