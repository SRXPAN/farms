// Package healthchecks sends zero-payload liveness pings to external Healthchecks endpoints.
package healthchecks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"farms/internal/config"
)

const (
	pingTimeout = 8 * time.Second
	userAgent   = "Frankenstein-Farm/1.0"
)

// Client sends empty POST pings to optional Healthchecks URLs.
// Secret URLs are never logged, returned in errors, or sent with payload data.
type Client struct {
	CycleURL      string
	BackupURL     string
	HTTPClient    *http.Client
	allowInsecure bool
}

// String prevents accidental disclosure of secret ping URLs when formatted.
func (c *Client) String() string { return "Healthchecks [redacted]" }

// FromConfig builds a production Client requiring https:// ping URLs.
// Returns nil when neither HEALTHCHECKS_CYCLE_URL nor HEALTHCHECKS_BACKUP_URL is set.
func FromConfig(cfg config.Config) *Client {
	cycle, _ := cfg.LookupSecret("HEALTHCHECKS_CYCLE_URL")
	backup, _ := cfg.LookupSecret("HEALTHCHECKS_BACKUP_URL")
	cycle = strings.TrimSpace(cycle)
	backup = strings.TrimSpace(backup)
	if cycle == "" && backup == "" {
		return nil
	}
	return &Client{
		CycleURL:   cycle,
		BackupURL:  backup,
		HTTPClient: defaultHTTPClient(),
	}
}

// NewForTest builds a Client that allows plain http:// URLs for local httptest servers.
func NewForTest(cycleURL, backupURL string, hc *http.Client) *Client {
	if hc == nil {
		hc = defaultHTTPClient()
	}
	return &Client{
		CycleURL:      strings.TrimSpace(cycleURL),
		BackupURL:     strings.TrimSpace(backupURL),
		HTTPClient:    hc,
		allowInsecure: true,
	}
}

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout: pingTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// PingCycle sends a zero-payload POST to CycleURL. No-op when c is nil or CycleURL is empty.
func (c *Client) PingCycle(ctx context.Context) error {
	if c == nil {
		return nil
	}
	return c.ping(ctx, c.CycleURL)
}

// PingBackup sends a zero-payload POST to BackupURL. No-op when c is nil or BackupURL is empty.
func (c *Client) PingBackup(ctx context.Context) error {
	if c == nil {
		return nil
	}
	return c.ping(ctx, c.BackupURL)
}

func (c *Client) validateURL(raw string) error {
	if strings.ContainsAny(raw, "\r\n\t ") {
		return errors.New("healthchecks: некоректний URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("healthchecks: некоректний URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if c.allowInsecure {
		if scheme != "http" && scheme != "https" {
			return errors.New("healthchecks: некоректний URL")
		}
		return nil
	}
	if scheme != "https" {
		return errors.New("healthchecks: очікується https:// URL")
	}
	return nil
}

func (c *Client) httpClient() *http.Client {
	base := c.HTTPClient
	if base == nil {
		return defaultHTTPClient()
	}
	clone := *base
	if clone.Timeout <= 0 {
		clone.Timeout = pingTimeout
	}
	clone.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &clone
}

func (c *Client) ping(ctx context.Context, rawURL string) error {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return nil
	}
	if err := c.validateURL(target); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, http.NoBody)
	if err != nil {
		return errors.New("healthchecks: некоректний запит")
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New("healthchecks: мережева помилка")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("healthchecks: HTTP %d", resp.StatusCode)
	}
	return nil
}
