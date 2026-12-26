// Package commons finds CC0 audio on Wikimedia Commons. Only this archive is used: it needs no key and
// removes files with a false licence, while open uploads elsewhere label chart hits as CC0.
package commons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	apiHost   = "commons.wikimedia.org"
	fileHost  = "upload.wikimedia.org"
	userAgent = "farm-workbench/1.0"
	// MaxBytes is the same limit as a manual upload.
	MaxBytes = 50 << 20
)

// ErrBusy means the archive asked to come back later.
var ErrBusy = errors.New("архів Wikimedia зараз перевантажений, спробуйте за хвилину")

// Track is one freely licensed file. Title is the page name, e.g. "File:Song.ogg".
type Track struct {
	Title   string  `json:"title"`
	Name    string  `json:"name"`
	Author  string  `json:"author"`
	Seconds float64 `json:"seconds"`
	Page    string  `json:"page"`
	Ext     string  `json:"ext"`
	Bytes   int64   `json:"bytes"`
	url     string
}

// Client talks to the two Wikimedia hosts and to nothing else.
type Client struct {
	HTTP  *http.Client
	Pause time.Duration // before the only retry; the archive asks for about six seconds
}

func New() *Client {
	return &Client{Pause: 7 * time.Second, HTTP: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !allowed(r.URL) {
			return errors.New("неочікувана адреса архіву")
		}
		return nil
	}}}
}

func allowed(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && (u.Host == apiHost || u.Host == fileHost)
}

// bounds separates songs from short effects by length in seconds.
func bounds(kind string) (low, high float64) {
	if kind == "sfx" {
		return 0.1, 6
	}
	return 25, 600
}

// Search returns CC0 files of the wanted length, best match first.
func (c *Client) Search(ctx context.Context, kind, query string) ([]Track, error) {
	words := strings.FieldsFunc(query, func(r rune) bool { return strings.ContainsRune(`:"|()[]{}/\`, r) || r < ' ' })
	query = strings.Join(strings.Fields(strings.Join(words, " ")), " ")
	if n := len([]rune(query)); n < 2 || n > 80 {
		return nil, errors.New("введіть від 2 до 80 символів")
	}
	// LL-Q marks a huge set of single recorded words.
	found, err := c.query(ctx, url.Values{"generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"50"},
		"gsrsearch": {query + ` filetype:audio -intitle:"LL-Q"`}})
	if err != nil {
		return nil, err
	}
	low, high := bounds(kind)
	out := []Track{}
	for _, t := range found {
		if t.Seconds >= low && t.Seconds <= high {
			out = append(out, t)
		}
	}
	return out, nil
}

var titleRe = regexp.MustCompile(`^File:[^\x00-\x1f|#<>\[\]{}]{1,230}$`)

// Get reads one file again, so a licence is always checked at the moment of the import.
func (c *Client) Get(ctx context.Context, title string) (Track, error) {
	if !titleRe.MatchString(title) {
		return Track{}, errors.New("некоректна назва файлу Commons")
	}
	found, err := c.query(ctx, url.Values{"titles": {title}})
	if err != nil {
		return Track{}, err
	}
	if len(found) != 1 {
		return Track{}, errors.New("файл недоступний або вже не під CC0")
	}
	return found[0], nil
}

type page struct {
	Title string `json:"title"`
	Index int    `json:"index"`
	Info  []struct {
		Size     int64   `json:"size"`
		Duration float64 `json:"duration"`
		URL      string  `json:"url"`
		Page     string  `json:"descriptionurl"`
		Meta     map[string]struct {
			Value any `json:"value"`
		} `json:"extmetadata"`
	} `json:"imageinfo"`
}

// query tries once more after a pause: the search of the archive is often busy for a moment only.
func (c *Client) query(ctx context.Context, q url.Values) ([]Track, error) {
	found, err := c.ask(ctx, q)
	if !errors.Is(err, ErrBusy) {
		return found, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(c.Pause):
		return c.ask(ctx, q)
	}
}

func (c *Client) ask(ctx context.Context, q url.Values) ([]Track, error) {
	for k, v := range map[string]string{"action": "query", "format": "json", "formatversion": "2", "prop": "imageinfo", "maxlag": "5",
		"iiprop": "url|size|mime|extmetadata", "iiextmetadatafilter": "License|Artist|Restrictions"} {
		q.Set(k, v)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := c.get(ctx, "https://"+apiHost+"/w/api.php?"+q.Encode())
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var doc struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Query struct {
			Pages []page `json:"pages"`
		} `json:"query"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&doc); err != nil {
		return nil, errors.New("архів відповів незрозуміло")
	}
	if code := doc.Error.Code; code != "" {
		if strings.Contains(code, "busy") || code == "maxlag" || code == "ratelimited" {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("архів відхилив запит (%s)", code)
	}
	slices.SortFunc(doc.Query.Pages, func(a, b page) int { return a.Index - b.Index })
	out := []Track{}
	for _, p := range doc.Query.Pages {
		if t, ok := p.track(); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

var (
	tagRe = regexp.MustCompile(`<[^>]*>`)
	exts  = map[string]string{".mp3": ".mp3", ".ogg": ".ogg", ".oga": ".ogg", ".wav": ".wav", ".flac": ".flac"}
)

func (p page) track() (Track, bool) {
	if len(p.Info) != 1 {
		return Track{}, false
	}
	i := p.Info[0]
	meta := func(k string) string {
		s, _ := i.Meta[k].Value.(string)
		return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(s, " "))), " ")
	}
	u, err := url.Parse(i.URL)
	if err != nil || !allowed(u) || u.Host != fileHost || i.Size <= 0 || i.Size > MaxBytes {
		return Track{}, false
	}
	ext := exts[strings.ToLower(path.Ext(u.Path))]
	// CC0 only: "public domain" often depends on the country, and CC BY needs a credit in every post.
	if ext == "" || meta("License") != "cc0" || meta("Restrictions") != "" || !titleRe.MatchString(p.Title) {
		return Track{}, false
	}
	u.RawQuery = ""
	name := strings.TrimPrefix(p.Title, "File:")
	author := []rune(meta("Artist"))
	return Track{Title: p.Title, Name: strings.TrimSuffix(name, path.Ext(name)), Author: string(author[:min(len(author), 120)]),
		Seconds: i.Duration, Page: i.Page, Ext: ext, Bytes: i.Size, url: u.String()}, true
}

func (c *Client) get(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("архів Wikimedia недоступний")
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable {
		return nil, ErrBusy
	}
	return nil, fmt.Errorf("архів відповів кодом %d", res.StatusCode)
}

// Download saves the file under target, whole or not at all.
func (c *Client) Download(ctx context.Context, t Track, target string) error {
	res, err := c.get(ctx, t.url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), "*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(res.Body, MaxBytes+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if n != t.Bytes {
		return errors.New("файл завантажився не повністю")
	}
	return os.Rename(f.Name(), target)
}
