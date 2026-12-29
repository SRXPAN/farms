package db

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Store only platform permalinks. Drop share/tracking parameters and never accept credentials.
var postPaths = map[string]*regexp.Regexp{
	"youtube":   regexp.MustCompile("^/(shorts|live)/[a-zA-Z0-9_-]{11}/?$"),
	"tiktok":    regexp.MustCompile("^/@[a-zA-Z0-9_.]+/video/[0-9]+/?$"),
	"instagram": regexp.MustCompile("^/(p|reels?)/[A-Za-z0-9_-]+/?$"),
	"facebook":  regexp.MustCompile("^/(reel|[a-zA-Z0-9_.]+/videos)/[0-9]+/?$"),
	"threads":   regexp.MustCompile("^/@[a-zA-Z0-9_.]+/post/[a-zA-Z0-9_-]+/?$"),
	"x":         regexp.MustCompile("^/[a-zA-Z0-9_]+/status/[0-9]+/?$"),
}
var videoID = regexp.MustCompile("^[a-zA-Z0-9_-]{11}$")

func PostURL(platform, handle, raw string) (string, error) {
	bad := errors.New("перевірте HTTPS-посилання на пост і акаунт платформи")
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 1024 || u.Scheme != "https" || u.User != nil || u.Host == "" || u.RawPath != "" {
		return "", bad
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	path := strings.TrimSuffix(u.Path, "/")
	if platform == "youtube" {
		if host == "youtu.be" && videoID.MatchString(strings.TrimPrefix(path, "/")) {
			path = "/shorts" + path
			host = "youtube.com"
		}
		if host == "youtube.com" && path == "/watch" && videoID.MatchString(u.Query().Get("v")) {
			path = "/shorts/" + u.Query().Get("v")
		}
	}
	if !(host == platform+".com" || platform == "threads" && host == "threads.net") || postPaths[platform] == nil || !postPaths[platform].MatchString(path) {
		return "", bad
	}
	if platform == "tiktok" && !strings.EqualFold(strings.Split(path, "/")[1], "@"+strings.TrimPrefix(handle, "@")) {
		return "", bad
	}
	return "https://" + host + path, nil
}

// ErrPlanChanged tells a running pass that somebody changed the post after the pass had read it.
var ErrPlanChanged = errors.New("план цієї публікації щойно змінили, оновіть календар")

// ClaimDelivery snapshots the operator's visibility before the adapter starts.
// A crash must never promote a private attempt to the account's default public audience. The caller read the post before a
// long pass: a post that was moved, taken out or given another text meanwhile is not claimed.
func (s *Store) ClaimDelivery(ctx context.Context, p Publication, visibility, boot string, now time.Time) (bool, error) {
	if !ValidVisibility(p.Platform, visibility) || (p.Status != "EXPORTED" && p.Status != "SCHEDULED") || boot == "" {
		return false, errors.New("некоректний слот публікації")
	}
	var claimed bool
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		ts := FormatTime(now)
		res, err := c.ExecContext(ctx, `UPDATE publications AS p SET status='PUBLISHING',studio_visibility=?,worker_boot_id=?,locked_at=?,updated_at=?
 WHERE id=? AND account_id=? AND platform=? AND status=? AND scheduled_at=? AND caption_text=? AND commit_point_reached=0 AND (next_retry_at IS NULL OR next_retry_at<=?)
 AND `+geoQueued, visibility, boot, ts, ts, p.ID, p.AccountID, p.Platform, p.Status, p.ScheduledAt, p.CaptionText, ts)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n == 1
		return err
	})
	return claimed, err
}

func (s *Store) ConfirmExport(ctx context.Context, id, raw, visibility string, now time.Time) error {
	return s.confirmPost(ctx, id, raw, visibility, "EXPORTED", now)
}

func (s *Store) confirmPost(ctx context.Context, id, raw, visibility, from string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var platform, handle string
		if err := c.QueryRowContext(ctx, `SELECT p.platform,a.handle FROM publications p JOIN platform_accounts a ON p.account_id=a.id WHERE p.id=? AND p.status=?`, id, from).Scan(&platform, &handle); err != nil {
			return errors.New("статус слота змінився, оновіть список")
		}
		if visibility != "public" && visibility != "private" && !(platform == "youtube" && visibility == "unlisted") && !(from == "EXPORTED" && visibility == "") {
			return errors.New("вкажіть фактичну видимість поста")
		}
		link, err := PostURL(platform, handle, raw)
		if err != nil {
			return err
		}
		var duplicate bool
		if err = c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM publications WHERE id<>? AND status='PUBLISHED' AND replace(post_url,'https://www.','https://')=?)`, id, link).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate {
			return errors.New("цей пост вже зараховано в іншому слоті")
		}
		ts := FormatTime(now)
		return c.QueryRowContext(ctx, `UPDATE publications SET status='PUBLISHED',post_url=?,studio_visibility=nullif(?,''),published_at=?,updated_at=?,
 commit_point_reached=1,worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,error_code=NULL,error_reason=NULL
 WHERE id=? AND status=? RETURNING id`, link, visibility, ts, ts, id, from).Scan(&id)
	})
}
