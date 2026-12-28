// Package meta provides explicit container operations. No automatic publishing or retries.
package meta

import (
	"context"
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
)

var numeric = regexp.MustCompile("^[0-9]{1,40}$")
var ErrDisabled = errors.New("Meta API не налаштовано")

type Client struct {
	token, base, user string
	threads           bool
	http              *http.Client
	cfg               config.Config // where the token is read again before every request
	owner             string        // the parameter with the account ID
}

func (c Client) String() string   { return "Meta [redacted]" }
func (c Client) GoString() string { return c.String() }

func New(cfg config.Config, platform string) (*Client, error) {
	key, base := "IG_USER_ID", "https://graph.facebook.com/v24.0/"
	if platform == "threads" {
		key = "THREADS_USER_ID"
		base = "https://graph.threads.net/v1.0/"
	} else if platform != "instagram" {
		return nil, errors.New("expected instagram or threads")
	}
	token, _ := cfg.LookupSecret("META_ACCESS_TOKEN")
	user, _ := cfg.LookupSecret(key)
	if token == "" || user == "" {
		return nil, ErrDisabled
	}
	if !numeric.MatchString(user) || strings.ContainsAny(token, " \r\n\t") {
		return nil, errors.New("invalid Meta configuration")
	}
	return &Client{cfg: cfg, owner: key, token: token, user: user, base: base, threads: platform == "threads", http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type result struct {
	ID     string `json:"id"`
	Code   string `json:"status_code"`
	Status string `json:"status"`
}

func (c *Client) request(ctx context.Context, path string, params url.Values) (result, error) {
	var out result
	token := c.token
	if c.owner != "" {
		fresh, err := c.cfg.LiveSecret("META_ACCESS_TOKEN", c.owner)
		if err != nil {
			return out, err
		}
		token = fresh
	}
	method := "POST"
	if params == nil {
		method = "GET"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(params.Encode()))
	if err != nil {
		return out, errors.New("invalid Meta request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return out, errors.New("Meta transport failure")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return out, fmt.Errorf("Meta HTTP %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&out) != nil {
		return result{}, errors.New("invalid Meta response")
	}
	if method == "POST" && (!numeric.MatchString(out.ID) || out.ID == token) {
		return result{}, errors.New("missing Meta ID")
	}
	return out, nil
}
func (c *Client) Create(ctx context.Context, video, caption string) (string, error) {
	u, e := url.Parse(video)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("expected HTTPS video URL")
	}
	path, kind, key := "media", "REELS", "caption"
	if c.threads {
		path, kind, key = "threads", "VIDEO", "text"
	}
	res, e := c.request(ctx, c.user+"/"+path, url.Values{"media_type": {kind}, "video_url": {video}, key: {caption}})
	return res.ID, e
}
func (c *Client) Status(ctx context.Context, id string) (string, error) {
	if !numeric.MatchString(id) {
		return "", errors.New("invalid container")
	}
	field := "status_code"
	if c.threads {
		field = "status"
	}
	r, e := c.request(ctx, id+"?fields="+field, nil)
	if e != nil {
		return "", e
	}
	status := r.Code
	if c.threads {
		status = r.Status
	}
	switch status {
	case "FINISHED", "ERROR", "EXPIRED", "IN_PROGRESS", "PUBLISHED":
		return status, nil
	}
	return "", errors.New("unknown Meta status")
}
func (c *Client) Publish(ctx context.Context, id string) (string, error) {
	state, e := c.Status(ctx, id)
	if e != nil {
		return "", e
	}
	if state != "FINISHED" {
		return "", errors.New("container not ready")
	}
	path := "media_publish"
	if c.threads {
		path = "threads_publish"
	}
	r, e := c.request(ctx, c.user+"/"+path, url.Values{"creation_id": {id}})
	return r.ID, e
}
