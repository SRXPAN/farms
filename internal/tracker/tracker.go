// Package tracker signs individual CTA links and pulls an outbound-only D1 mirror.
package tracker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
)

type Client struct {
	Origin        string
	sign, token   string
	appendCaption bool
	transport     http.RoundTripper
}

var keyPattern = regexp.MustCompile("^[!-~]{32,256}$")
var errConfig = errors.New("tracker: перевірте HTTPS origin, два різні ключі та режим підпису")

func New(c config.Config) (Client, error) {
	var t Client
	raw, _ := c.LookupSecret("TRACKER_ORIGIN")
	t.sign, _ = c.LookupSecret("TRACKER_SIGNING_SECRET")
	t.token, _ = c.LookupSecret("TRACKER_PULL_TOKEN")
	caption, _ := c.LookupSecret("TRACKER_APPEND_CAPTION")
	if raw == "" && t.sign == "" && t.token == "" && caption != "true" {
		return t, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.TrimSuffix(raw, "/") != "https://"+u.Host ||
		!keyPattern.MatchString(t.sign) || !keyPattern.MatchString(t.token) || t.sign == t.token || caption != "" && caption != "true" && caption != "false" {
		return Client{}, errConfig
	}
	t.Origin = "https://" + strings.ToLower(u.Host)
	t.appendCaption = caption == "true"
	return t, nil
}

func (t Client) signLink(brand, platform, slug, offer string) string {
	path := brand + "/" + platform + "/" + slug
	mac := hmac.New(sha256.New, []byte(t.sign))
	_, _ = io.WriteString(mac, path+"\n"+offer)
	return t.Origin + "/r/" + path + "." + hex.EncodeToString(mac.Sum(nil)[:16])
}

// Do not redirect a previously rendered CTA to a different offer after a brand edit.
func (t Client) Attach(p *db.Publication, brand, offer, resolved string) error {
	if t.Origin == "" || resolved == "" {
		return nil
	}
	u, err := url.Parse(offer)
	tag, _ := url.Parse(resolved)
	if !models.IsValidSafeID(brand) || !models.IsValidSafeID(p.Platform) || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || tag == nil {
		return errConfig
	}
	expected, err := monetize.OfferURL(offer, tag.Query().Get("utm_source"), tag.Query().Get("utm_campaign"), p.VariantID)
	if err != nil || expected != resolved {
		return fmt.Errorf("tracker: змінився офер варіанта")
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	slug := hex.EncodeToString(nonce[:])
	p.RedirectSlug = &slug
	p.TrackerOrigin = t.Origin
	p.TrackingURL = t.signLink(brand, p.Platform, slug, offer)
	if t.appendCaption {
		p.CaptionText = strings.TrimSpace(p.CaptionText + "\n" + p.TrackingURL)
	}
	return nil
}

type page struct {
	Events []db.TrackerEvent `json:"events"`
	More   *bool             `json:"more"`
}

func (t Client) read(ctx context.Context, seq int64) (page, error) {
	var p page
	client := http.Client{Timeout: 12 * time.Second, Transport: t.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/events?after=%d", t.Origin, seq), nil)
	if err != nil {
		return p, errConfig
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	resp, err := client.Do(req)
	if err != nil {
		return p, fmt.Errorf("tracker: немає зв’язку")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return p, fmt.Errorf("tracker HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 {
		return p, fmt.Errorf("tracker: некоректна відповідь")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(&struct{}{}) != io.EOF || p.Events == nil || p.More == nil {
		return page{}, fmt.Errorf("tracker: некоректна сторінка")
	}
	return p, nil
}

func (t Client) Sync(ctx context.Context, s *db.Store) (err error) {
	if t.Origin == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	defer func() {
		if err != nil {
			recovery, done := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer done()
			err = errors.Join(err, s.TrackerFailed(recovery, t.Origin))
		}
	}()
	for i := 0; i < 50; i++ {
		after, err := s.TrackerCursor(ctx, t.Origin)
		if err != nil {
			return err
		}
		p, err := t.read(ctx, after)
		if err != nil {
			return err
		}
		if err = s.MirrorPage(ctx, t.Origin, after, p.Events, *p.More, time.Now()); err != nil {
			return err
		}
		if !*p.More {
			return nil
		}
	}
	return errors.New("tracker: понад 5000 подій, потрібен наступний збір")
}
