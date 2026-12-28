package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// account names the bot of a key without the secret part of it.
func account(token string) string {
	number, _, _ := strings.Cut(token, ":")
	if _, err := strconv.ParseUint(number, 10, 64); err == nil {
		return number
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

func offsetKey(token string) string { return "telegram:offset:" + account(token) }

// next returns the number of the first message this farm has not read yet.
func (b *Bot) next(ctx context.Context, token string) int64 {
	who := account(token)
	b.mu.Lock()
	n, known := b.offset[who]
	b.mu.Unlock()
	if known || b.store == nil {
		return n
	}
	if raw, ok, err := b.store.GetRuntimeState(ctx, offsetKey(token)); err == nil && ok {
		n, _ = strconv.ParseInt(raw, 10, 64)
	}
	b.mu.Lock()
	b.offset[who] = n
	b.mu.Unlock()
	return n
}

// read marks a message before it is carried out. A crash in the middle loses one command instead of repeating it.
func (b *Bot) read(ctx context.Context, token string, id int64) error {
	if b.store != nil {
		if err := b.store.SetRuntimeState(ctx, offsetKey(token), strconv.FormatInt(id+1, 10), time.Now()); err != nil {
			return err
		}
	}
	b.mu.Lock()
	b.offset[account(token)] = id + 1
	b.mu.Unlock()
	return nil
}

// Poll is the only reader of messages in the farm. While an account is being linked it reads the bot of the link, which may
// be a new one: Telegram gives the messages of a bot to one reader at a time.
func (b *Bot) Poll(ctx context.Context, desk Desk) {
	conflicts := 0
	for ctx.Err() == nil {
		wait, stop := context.WithCancel(ctx)
		b.mu.Lock()
		b.stop = stop
		b.mu.Unlock()
		at := b.source()
		if at.token == "" {
			pause(wait, 5*time.Second)
			stop()
			continue
		}
		var batch []update
		err := b.callAs(wait, at, "getUpdates", map[string]any{"offset": b.next(ctx, at.token), "timeout": 25, "allowed_updates": []string{"message", "callback_query"}}, &batch)
		if wait.Err() != nil { // the settings have changed or the farm is stopping
			continue
		}
		kind := KindOf(err)
		if kind == Unsure {
			kind = Offline // a wait without an answer loses nothing
		}
		b.mu.Lock()
		b.reading, b.polled = kind, b.polled || err == nil
		b.mu.Unlock()
		if err != nil {
			if kind == Conflict {
				conflicts++
			}
			pause(wait, patience(err, kind, conflicts))
			stop()
			continue
		}
		conflicts = 0
		for _, u := range batch {
			if ctx.Err() != nil {
				break
			}
			if b.source().token != at.token {
				break // the message came to a bot that is no longer connected
			}
			if u.ID < b.next(ctx, at.token) {
				continue
			}
			if b.read(ctx, at.token, u.ID) != nil {
				pause(wait, 5*time.Second)
				break
			}
			if b.arrived(ctx, at, u) {
				continue
			}
			if b.now().token == at.token {
				b.handle(ctx, u, desk)
			}
		}
		stop()
	}
}

// patience is the time before the next question. Two readers of one bot throw each other out, so this one gives way.
// The first conflict is often our own wait from before a restart. Refresh ends any pause.
func patience(err error, kind FaultKind, conflicts int) time.Duration {
	var f *Fault
	if errors.As(err, &f) && f.Wait > 0 {
		return f.Wait
	}
	switch kind {
	case Conflict:
		if conflicts == 1 {
			return 30 * time.Second
		}
		return 5 * time.Minute
	case Webhook, BadToken:
		return 5 * time.Minute
	case Limit:
		return 30 * time.Second
	}
	return 5 * time.Second
}

func pause(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
