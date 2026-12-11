package server

import (
	"context"
	"os"
	"testing"
	"time"

	"farms/internal/db"
)

func TestRetryNowLockAndBackoff(t *testing.T) {
	s, store, _ := newTestServer(t)
	if err := os.WriteFile(s.opts.EnvPath, []byte("LLM_PROVIDER=lmstudio\nLLM_MODEL=qwen\nHARDWARE_DEVICE=cpu\nDISK_MIN_FREE_GB=15\nJITTER_MIN_MINUTES=-15\nJITTER_MAX_MINUTES=25\nHTTP_ADDR=127.0.0.1:8080\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now()
	src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Writer().Exec("UPDATE sources SET next_retry_at=?,retry_count=2 WHERE id=?", db.FormatTime(now.Add(time.Hour)), src.ID); err != nil {
		t.Fatal(err)
	}
	lock, err := db.AcquireDaemonLock(s.opts.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	post := func(want int) {
		rec := do(t, s.Handler(), "POST", "/api/retry-now", map[string]string{"entity": " source ", "id": " " + src.ID + " "}, nil)
		s.run.wait()
		if rec.Code != want {
			t.Fatalf("want %d got %d: %s", want, rec.Code, rec.Body.String())
		}
	}
	post(202)
	if s.run.snapshot().Error == "" {
		t.Fatal("expected lock conflict")
	}
	if _, err = store.RetryNow(ctx, "source", src.ID, now.Add(time.Hour)); err == nil {
		t.Fatal("expired backoff accepted")
	}
	if status, err := store.RetryNow(ctx, "source", src.ID, now); err != nil || status != "PENDING" {
		t.Fatalf("lock conflict consumed backoff: %s %v", status, err)
	}
	post(400)
	rows, err := store.ListSources(ctx)
	if err != nil || len(rows) != 1 || rows[0].RetryCount != 2 || rows[0].NextRetryAt != nil {
		t.Fatalf("retry state: %+v %v", rows, err)
	}
}
