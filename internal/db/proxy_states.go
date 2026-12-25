package db

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"
)

// Proxy states (0025). A proxy is its env key name; a key without a row is active.
const (
	ProxyActive   = "active"
	ProxyBurned   = "burned"
	ProxyDisabled = "disabled"
)

// ProxyUser is a channel or phone that routes through a key.
type ProxyUser struct {
	Kind   string `json:"kind"` // channel | phone
	ID     string `json:"id"`
	Label  string `json:"label"`
	Banned bool   `json:"banned"`
}

// ProxyState is one key with its status and users. Configured reports that the key has a value in
// .env or the environment; the value itself is never read here.
type ProxyState struct {
	EnvKey        string      `json:"env_key"`
	Status        string      `json:"status"`
	BurnedAt      *string     `json:"burned_at"`
	BurnedReason  string      `json:"burned_reason"`
	LastIP        string      `json:"last_ip"`
	LastCheckedAt *string     `json:"last_checked_at"`
	Configured    bool        `json:"configured"`
	UsedBy        []ProxyUser `json:"used_by"`
}

// ValidProxyKey reports whether k is a PROXY_… name accepted everywhere else.
func ValidProxyKey(k string) bool { return proxyKey.MatchString(k) }

func proxyStatus(ctx context.Context, q studioReader, key string) (string, error) {
	var st string
	err := q.QueryRowContext(ctx, `SELECT status FROM proxy_states WHERE env_key=?`, key).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return ProxyActive, nil
	}
	return st, err
}

// ProxyStatus returns active, burned or disabled for a key ("" is reported as active).
func (s *Store) ProxyStatus(ctx context.Context, key string) (string, error) {
	if strings.TrimSpace(key) == "" {
		return ProxyActive, nil
	}
	return proxyStatus(ctx, s.reader, key)
}

// usableProxy refuses a burned or disabled key for a channel or phone unless it is already their
// current key (saving other delivery settings must not fail). A burned address never goes to a
// new account by accident, whichever form assigns it.
func usableProxy(ctx context.Context, q studioReader, key, current string) error {
	if key == "" || key == current {
		return nil
	}
	st, err := proxyStatus(ctx, q, key)
	if err != nil || st == ProxyActive {
		return err
	}
	word := map[string]string{ProxyBurned: "спалений", ProxyDisabled: "вимкнений"}[st]
	return errors.New("проксі " + key + " позначено як " + word + ": оберіть інший або поверніть його в роботу")
}

func setProxyStatus(ctx context.Context, c *sql.Conn, key, status, reason string, now time.Time) error {
	if !ValidProxyKey(key) {
		return errors.New("очікується назва PROXY_… без URL або пароля")
	}
	if status != ProxyActive && status != ProxyBurned && status != ProxyDisabled {
		return errors.New("стан проксі: active, burned або disabled")
	}
	ts := FormatTime(now)
	var burnedAt any
	if status == ProxyBurned {
		burnedAt = ts
	} else {
		reason = ""
	}
	_, err := c.ExecContext(ctx, `INSERT INTO proxy_states(env_key, status, burned_at, burned_reason, updated_at) VALUES(?1,?2,?3,?4,?5)
 ON CONFLICT(env_key) DO UPDATE SET status=?2, burned_at=CASE WHEN ?2='burned' THEN coalesce(proxy_states.burned_at, ?3) END,
 burned_reason=?4, updated_at=?5`, key, status, burnedAt, strings.TrimSpace(reason), ts)
	return err
}

// SetProxyStatus is the owner's manual mark: burn a key, disable it or return it to service.
func (s *Store) SetProxyStatus(ctx context.Context, key, status, reason string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return setProxyStatus(ctx, c, key, status, reason, now) })
}

// RecordProxyIP remembers the exit IP of the last successful check of a key.
func (s *Store) RecordProxyIP(ctx context.Context, key, ip string, now time.Time) error {
	if !ValidProxyKey(key) || strings.TrimSpace(ip) == "" {
		return nil
	}
	ts := FormatTime(now)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO proxy_states(env_key, last_ip, last_checked_at, updated_at) VALUES(?1,?2,?3,?3)
 ON CONFLICT(env_key) DO UPDATE SET last_ip=?2, last_checked_at=?3, updated_at=?3`, key, strings.TrimSpace(ip), ts)
		return err
	})
}

// ListProxies merges configured keys, keys in use by channels and phones, and stored states.
// Burned keys sort last so a form never offers one first.
func (s *Store) ListProxies(ctx context.Context, configured []string) ([]ProxyState, error) {
	byKey := map[string]*ProxyState{}
	get := func(k string) *ProxyState {
		if p := byKey[k]; p != nil {
			return p
		}
		p := &ProxyState{EnvKey: k, Status: ProxyActive, UsedBy: []ProxyUser{}}
		byKey[k] = p
		return p
	}
	for _, k := range configured {
		if ValidProxyKey(k) {
			get(k).Configured = true
		}
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT env_key, status, burned_at, burned_reason, last_ip, last_checked_at FROM proxy_states`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var st ProxyState
		if err := rows.Scan(&k, &st.Status, &st.BurnedAt, &st.BurnedReason, &st.LastIP, &st.LastCheckedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p := get(k)
		p.Status, p.BurnedAt, p.BurnedReason, p.LastIP, p.LastCheckedAt = st.Status, st.BurnedAt, st.BurnedReason, st.LastIP, st.LastCheckedAt
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	users, err := s.reader.QueryContext(ctx, `
SELECT 'channel', a.id, a.platform || ' @' || ltrim(a.handle,'@'), a.account_status='BANNED', a.proxy_env_key
FROM platform_accounts a WHERE a.proxy_env_key!=''
UNION ALL
SELECT 'phone', d.id, coalesce(nullif(d.label,''), d.model, d.serial), 0, d.proxy_env_key
FROM android_devices d WHERE d.proxy_env_key!=''`)
	if err != nil {
		return nil, err
	}
	defer users.Close()
	for users.Next() {
		var u ProxyUser
		var k string
		if err := users.Scan(&u.Kind, &u.ID, &u.Label, &u.Banned, &k); err != nil {
			return nil, err
		}
		if ValidProxyKey(k) {
			get(k).UsedBy = append(get(k).UsedBy, u)
		}
	}
	if err := users.Err(); err != nil {
		return nil, err
	}
	out := make([]ProxyState, 0, len(byKey))
	for _, p := range byKey {
		out = append(out, *p)
	}
	rank := map[string]int{ProxyActive: 0, ProxyDisabled: 1, ProxyBurned: 2}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].Status] != rank[out[j].Status] {
			return rank[out[i].Status] < rank[out[j].Status]
		}
		return out[i].EnvKey < out[j].EnvKey
	})
	return out, nil
}
