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
	cfg           config.Config // where the token is read again before every request
}

var keyPattern = regexp.MustCompile("^[!-~]{32,256}$")
var errConfig = errors.New("tracker: перевірте HTTPS origin, два різні ключі та режим підпису")

// New constructs a tracker Client from config.
//
// Supported keys:
//   - TRACKER_ORIGIN (alias: TRACKER_API_URL): HTTPS origin without path or credentials
//   - TRACKER_PULL_TOKEN (alias: TRACKER_API_TOKEN): Bearer token for /events pulls
//   - TRACKER_SIGNING_SECRET: optional for pull-only setups; required to sign /r/... redirect URLs.
//     When set, it must match keyPattern and differ from TRACKER_PULL_TOKEN/TRACKER_API_TOKEN.
//   - TRACKER_APPEND_CAPTION: "true" or "false"
func New(c config.Config) (Client, error) {
	var t Client
	raw, _ := c.LookupSecret("TRACKER_ORIGIN")
	if raw == "" {
		raw, _ = c.LookupSecret("TRACKER_API_URL")
	}
	t.sign, _ = c.LookupSecret("TRACKER_SIGNING_SECRET")
	t.token, _ = c.LookupSecret("TRACKER_PULL_TOKEN")
	if t.token == "" {
		t.token, _ = c.LookupSecret("TRACKER_API_TOKEN")
	}
	caption, _ := c.LookupSecret("TRACKER_APPEND_CAPTION")
	if raw == "" && t.sign == "" && t.token == "" && caption != "true" {
		return t, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.TrimSuffix(raw, "/") != "https://"+u.Host ||
		!keyPattern.MatchString(t.token) ||
		(t.sign != "" && (!keyPattern.MatchString(t.sign) || t.sign == t.token)) ||
		caption != "" && caption != "true" && caption != "false" {
		return Client{}, errConfig
	}
	t.Origin = "https://" + strings.ToLower(u.Host)
	t.appendCaption = caption == "true"
	t.cfg = c
	return t, nil
}

func (t Client) signLink(brand, platform, slug, offer string) string {
	path := brand + "/" + platform + "/" + slug
	mac := hmac.New(sha256.New, []byte(t.sign))
	_, _ = io.WriteString(mac, path+"\n"+offer)
	return t.Origin + "/r/" + path + "." + hex.EncodeToString(mac.Sum(nil)[:16])
}

// TestLink is a signed link that belongs to no post. It proves that the tracker knows the signing key.
func (t Client) TestLink(brand, offer string) string {
	if t.Origin == "" || t.sign == "" || !models.IsValidSafeID(brand) {
		return ""
	}
	return t.signLink(brand, "youtube", strings.Repeat("0", 32), offer)
}

// Do not redirect a previously rendered CTA to a different offer after a brand edit.
func (t Client) Attach(p *db.Publication, brand, offer, resolved string) error {
	if t.Origin == "" || t.sign == "" || resolved == "" {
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
	// YouTube Shorts descriptions do not make URLs clickable; keep TrackingURL for BioPage/channel links only.
	if t.appendCaption && p.Platform != "youtube" {
		p.CaptionText = strings.TrimSpace(p.CaptionText + "\n" + p.TrackingURL)
	}
	return nil
}

type wirePage struct {
	Events []db.TrackerEvent `json:"events"`
	More   *bool             `json:"more"`
}

type page struct {
	Events []db.TrackerEvent
	More   bool
}

// liveToken returns the token of this moment: a sync takes up to 50 requests, and the owner may disconnect meanwhile.
func (t Client) liveToken() (string, error) {
	if !t.cfg.FromFile() {
		return t.token, nil
	}
	now, err := t.cfg.Live()
	if err != nil {
		return "", errConfig
	}
	fresh, err := New(now)
	switch {
	case err != nil:
		return "", err
	case fresh.token == "":
		return "", config.ErrDisconnected
	case fresh.Origin != t.Origin:
		return "", config.ErrChanged
	}
	return fresh.token, nil
}

func (t Client) read(ctx context.Context, seq int64) (page, error) {
	token, err := t.liveToken()
	if err != nil {
		return page{}, err
	}
	var wp wirePage
	client := http.Client{Timeout: 12 * time.Second, Transport: t.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/events?after=%d", t.Origin, seq), nil)
	if err != nil {
		return page{}, errConfig
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return page{}, fmt.Errorf("tracker: немає зв’язку")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return page{}, fmt.Errorf("tracker HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 {
		return page{}, fmt.Errorf("tracker: некоректна відповідь")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&wp) != nil || dec.Decode(&struct{}{}) != io.EOF || wp.Events == nil || wp.More == nil {
		return page{}, fmt.Errorf("tracker: некоректна сторінка")
	}
	return page{Events: wp.Events, More: *wp.More}, nil
}
