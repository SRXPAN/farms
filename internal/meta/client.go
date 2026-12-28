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
	key, owner        string        // the parameters with the token and with the account ID
}

func (c Client) String() string   { return "Meta [redacted]" }
func (c Client) GoString() string { return c.String() }

func New(cfg config.Config, platform string) (*Client, error) {
	a, err := For(cfg, platform)
	if err == nil {
		err = a.valid()
	}
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, key: a.TokenKey, owner: a.UserKey, token: a.Token, user: a.User, base: a.Base, threads: platform == "threads", http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// User is the number of the account the client publishes to.
func (c *Client) User() string { return c.user }

// Username asks the platform whose account it is.
func (c *Client) Username(ctx context.Context) (string, error) {
	r, err := c.request(ctx, c.user+"?fields=username", nil)
	if err == nil && r.Username == "" {
		err = errors.New("Meta не назвала акаунт")
	}
	return r.Username, err
}

type result struct {
	ID     string `json:"id"`
	Code   string `json:"status_code"`
	Status string `json:"status"`

	Username string `json:"username"`
}

func (c *Client) request(ctx context.Context, path string, params url.Values) (result, error) {
	var out result
	token := c.token
	if c.owner != "" {
		fresh, err := c.cfg.LiveSecret(c.key, c.owner, "IG_LOGIN")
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
		var refusal struct {
			Error struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&refusal)
		if known := Fault(refusal.Error.Code); known != nil {
			return out, known
		}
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
