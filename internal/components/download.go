package components

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Reasons a person can act on. Every other failure is a broken connection and is tried again.
var (
	ErrNoSpace = errors.New("на диску бракує місця")
	ErrCorrupt = errors.New("завантажений файл не збігається з підписаним переліком, його видалено")
	ErrOffline = errors.New("немає з’єднання з інтернетом. Завантажене збережено, повторіть пізніше")
)

type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

// downloader fetches files into one folder under the name of their SHA-256. A broken download stays there as .part and
// goes on from the same byte, a finished one is used without the network.
type downloader struct {
	client *http.Client
	dir    string
	stall  time.Duration // no bytes for that long is a broken connection
	pause  func(attempt int) time.Duration
	tries  int
}

func newDownloader(dir string) *downloader {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("забагато переадресацій")
		}
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return permanentError{errors.New("сервер переадресував на незахищену адресу")}
		}
		return nil
	}}
	return &downloader{client: client, dir: dir, stall: 30 * time.Second, tries: 6,
		pause: func(n int) time.Duration { return time.Duration(1<<min(n, 4)) * time.Second }}
}

func (d *downloader) ready(f File) string { return filepath.Join(d.dir, f.SHA256) }

// have is how much of the file is already on the disk.
func (d *downloader) have(f File) int64 {
	for _, name := range []string{d.ready(f), d.ready(f) + ".part"} {
		if info, err := os.Stat(name); err == nil {
			return min(info.Size(), f.Size)
		}
	}
	return 0
}

// fetch returns the path of a file whose size and SHA-256 are those of the signed list.
func (d *downloader) fetch(ctx context.Context, f File, progress func(have int64)) (string, error) {
	final, part := d.ready(f), d.ready(f)+".part"
	if sum, err := hashFile(final); err == nil {
		if sum == f.SHA256 {
			progress(f.Size)
			return final, nil
		}
		_ = os.Remove(final)
	}
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return "", diskError(err)
	}
	var last error
	corrupt := false
	for attempt := 0; attempt < d.tries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(d.pause(attempt)):
			}
		}
		before := d.have(f)
		err := d.pull(ctx, f, part, progress)
		if err == nil {
			sum, hashErr := hashFile(part)
			if hashErr != nil {
				return "", diskError(hashErr)
			}
			if sum == f.SHA256 {
				return final, diskError(os.Rename(part, final))
			}
			_ = os.Remove(part)
			if corrupt { // one more try covers a proxy that broke one transfer, twice is another file
				return "", ErrCorrupt
			}
			corrupt, err = true, ErrCorrupt
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, ErrNoSpace) || errors.As(err, new(permanentError)) {
			return "", err
		}
		if d.have(f) > before {
			attempt = 0 // a slow line that moves forward is not a failure
		}
		last = err
	}
	if errors.Is(last, ErrCorrupt) {
		return "", last
	}
	return "", fmt.Errorf("%w (%s)", ErrOffline, shortNetError(last))
}

func (d *downloader) pull(ctx context.Context, f File, part string, progress func(int64)) error {
	out, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return diskError(err)
	}
	defer out.Close()
	offset, err := out.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if offset > f.Size {
		offset = 0
	}
	if offset == f.Size {
		progress(offset)
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return permanentError{err}
	}
	req.Header.Set("User-Agent", "setup")
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)):
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		if resp.StatusCode != http.StatusOK { // an answer for another place of the file: start over
			return diskErrorOr(out.Truncate(0), errors.New("сервер не продовжив завантаження"))
		}
		offset = 0
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode >= 500:
		return fmt.Errorf("сервер відповів %d", resp.StatusCode)
	default:
		return permanentError{fmt.Errorf("сервер %s відповів %d, файл недоступний", req.URL.Host, resp.StatusCode)}
	}
	if err := out.Truncate(offset); err != nil {
		return diskError(err)
	}
	if _, err := out.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	watchdog := time.AfterFunc(d.stall, cancel)
	defer watchdog.Stop()
	buf := make([]byte, 256<<10)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			watchdog.Reset(d.stall)
			if offset += int64(n); offset > f.Size {
				_ = out.Truncate(0)
				return permanentError{ErrCorrupt}
			}
			if _, err := out.Write(buf[:n]); err != nil {
				return diskError(err)
			}
			progress(offset)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if offset < f.Size {
		return io.ErrUnexpectedEOF
	}
	return diskError(out.Sync())
}

func hashFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// diskError gives a full disk its own name; the code of Windows says nothing to a buyer.
func diskError(err error) error {
	if err != nil && isNoSpace(err) {
		return fmt.Errorf("%w: %v", ErrNoSpace, err)
	}
	return err
}

func diskErrorOr(err, other error) error {
	if err != nil {
		return diskError(err)
	}
	return other
}

// shortNetError drops the address, which may carry a signed query, and keeps the reason.
func shortNetError(err error) string {
	if err == nil {
		return "невідома причина"
	}
	text := err.Error()
	if i := strings.LastIndex(text, `": `); i >= 0 {
		text = text[i+3:]
	}
	if errors.Is(err, context.Canceled) {
		text = "сервер замовк"
	}
	return text
}
