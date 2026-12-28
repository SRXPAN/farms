package meta

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Meta downloads the video itself, so the address must open without a key from any place in the internet.
var (
	ErrNoVideo   = errors.New("у вашому сховищі ще немає цього відео. Завантажте його туди, і програма повторить сама")
	ErrOldVideo  = errors.New("у вашому сховищі лежить інша версія відео. Завантажте файл із папки готового відео")
	ErrStorage   = errors.New("сховище відео не відповідає. Перевірте його адресу в підключенні")
	ErrLocalHost = errors.New("адреса сховища відео видна лише у вашій мережі, а Meta завантажує файл з інтернету")
)

// Public checks the form of the address of the storage.
func Public(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("адреса сховища відео має починатися з https://")
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) ||
		host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return ErrLocalHost
	}
	return nil
}

// Reach asks for one byte of the video before Meta is told about it. size is the length of the finished file.
func (c *Client) Reach(ctx context.Context, video string, size int64) error {
	if err := Public(video); err != nil {
		return err
	}
	return reach(ctx, &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || r.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	}}, video, size)
}

func reach(ctx context.Context, client *http.Client, video string, size int64) error {
	req, err := http.NewRequestWithContext(ctx, "GET", video, nil)
	if err != nil {
		return ErrStorage
	}
	req.Header.Set("Range", "bytes=0-0")
	res, err := client.Do(req)
	if err != nil {
		return ErrStorage
	}
	defer res.Body.Close()
	_, _ = io.CopyN(io.Discard, res.Body, 1)
	total := res.ContentLength
	switch res.StatusCode {
	case http.StatusPartialContent:
		_, text, _ := strings.Cut(res.Header.Get("Content-Range"), "/")
		if total, err = strconv.ParseInt(text, 10, 64); err != nil {
			total = -1
		}
	case http.StatusOK:
		if strings.HasPrefix(res.Header.Get("Content-Type"), "text/") { // a page of the storage in place of the file
			return ErrNoVideo
		}
	default:
		if res.StatusCode >= 500 {
			return ErrStorage
		}
		return ErrNoVideo
	}
	if size > 0 && total >= 0 && total != size {
		return ErrOldVideo
	}
	return nil
}
