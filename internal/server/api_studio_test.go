package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioNodesReadAndSaveRealSettings(t *testing.T) {
	srv, store, _ := newTestServer(t)
	h := srv.Handler()
	ctx := context.Background()
	brand := map[string]any{"slug": "studio", "name": "Studio", "niche": "tech", "language": "en-US", "market_country": "US"}
	if rec := do(t, h, "POST", "/api/brands", brand, nil); rec.Code != http.StatusCreated {
		t.Fatalf("brand: %d %s", rec.Code, rec.Body)
	}
	brands, _ := store.ListBrands(ctx)
	b := brands[0].ID
	if rec := do(t, h, "POST", "/api/accounts", map[string]any{"brand_id": b, "platform": "youtube", "handle": "@studio"}, nil); rec.Code != http.StatusCreated {
		t.Fatalf("account: %d %s", rec.Code, rec.Body)
	}
	accounts, _ := store.ListAccounts(ctx, "")
	acc := accounts[0].ID

	for _, kind := range []string{"sources", "scout", "script", "voice", "render", "qc"} {
		rec := do(t, h, "GET", "/api/studio/node?type="+kind, nil, nil)
		var node studioNode
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &node) != nil || node.BrandID != b || node.Settings == nil {
			t.Fatalf("%s: %d %s", kind, rec.Code, rec.Body)
		}
	}
	if rec := do(t, h, "GET", "/api/studio/node?type=channel&id="+acc, nil, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"week_mask"`) {
		t.Fatalf("channel: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"type=nope", "type=channel&id=acc_missing", "type=phone&id=dev_missing", "type=scout&brand=../x"} {
		if rec := do(t, h, "GET", "/api/studio/node?"+bad, nil, nil); rec.Code < 400 {
			t.Errorf("%s must fail, got %d", bad, rec.Code)
		}
	}

	save := func(kind, id string, settings map[string]any) *http.Response {
		rec := do(t, h, "PUT", "/api/studio/node/settings", map[string]any{"type": kind, "id": id, "brand_id": b, "settings": settings}, nil)
		return rec.Result()
	}
	for kind, settings := range map[string]map[string]any{
		"scout":  {"shot_min_ms": 1500, "shot_max_ms": 4000, "hash_distance": 9, "stock_search": false},
		"script": {"target_duration_preset": "rewards_70s", "cta_rotation_mode": "always", "script_engine": "cloud"},
		"voice":  {"tts_engine": "piper", "voice_rate_pct": -8, "vad_pause_ms": 450, "vad_trim": false},
		"render": {"music_volume_pct": 12, "ducking": false, "memes": false},
		"qc":     {"auto_approve_policy": "qc_pass"},
	} {
		if res := save(kind, "", settings); res.StatusCode != http.StatusOK {
			t.Fatalf("%s save: %d", kind, res.StatusCode)
		}
	}
	st, _ := store.GetStudioBrand(ctx, b)
	media, _ := store.GetBrandMediaSettings(ctx, b)
	policy, _ := store.PolicyFor(ctx, b, "")
	if st.ShotMinMs != 1500 || st.HashDistance != 9 || st.StockSearch || st.TTSEngine != "piper" || st.VoiceRatePct != -8 ||
		st.VADPauseMs != 450 || st.MusicVolumePct != 12 || st.Ducking || st.ScriptEngine != "cloud" {
		t.Fatalf("studio settings not stored: %+v", st)
	}
	if media.VADTrim || media.Memes || !media.Music || policy.Preset != "rewards_70s" || policy.CTA != "always" || policy.Approve != "qc_pass" {
		t.Fatalf("existing settings not stored: %+v %+v", media, policy)
	}
	mask := strings.Repeat(strings.Repeat("0", 18)+"11"+strings.Repeat("0", 4), 7)
	if res := save("channel", acc, map[string]any{"week_mask": mask, "warmup_days": 6, "max_posts_per_day": 3}); res.StatusCode != http.StatusOK {
		t.Fatalf("channel save: %d", res.StatusCode)
	}
	if got, _ := store.GetPostingHours(ctx, acc); got != mask {
		t.Fatalf("week mask not stored: %q", got)
	}
	for kind, settings := range map[string]map[string]any{
		"scout":   {"hash_distance": 40},
		"voice":   {"music": true},
		"render":  {"shot_min_ms": 1000},
		"channel": {"week_mask": strings.Repeat("0", 168)},
	} {
		id := map[string]string{"channel": acc}[kind]
		if res := save(kind, id, settings); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s %v must be rejected, got %d", kind, settings, res.StatusCode)
		}
	}
	// The channel test plans slots only inside the open hours, without saving them.
	rec := do(t, h, "POST", "/api/studio/test-node", map[string]any{"type": "channel", "id": acc}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"slots"`) {
		t.Fatalf("channel test: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "POST", "/api/studio/test-node", map[string]any{"type": "scout", "brand_id": b}, nil); rec.Code != http.StatusOK {
		t.Fatalf("scout test: %d %s", rec.Code, rec.Body)
	}
}

func writeStudioTone(t *testing.T, path string) {
	t.Helper()
	const rate, frames = 8000, 8000
	pcm := make([]byte, frames*2)
	for i := 0; i < frames; i++ {
		v := int16(0)
		if i >= frames/2 {
			v = 16384
		}
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	head := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	head = binary.LittleEndian.AppendUint32(head, rate)
	head = binary.LittleEndian.AppendUint32(head, rate*2)
	head = append(head, 2, 0, 16, 0)
	head = append(head, []byte("data")...)
	head = binary.LittleEndian.AppendUint32(head, uint32(len(pcm)))
	if err := os.WriteFile(path, append(head, pcm...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWavPeaksAndSampleIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.wav")
	writeStudioTone(t, path)
	peaks, ms, err := wavPeaks(path, 10)
	if err != nil || ms != 1000 || len(peaks) != 10 || peaks[0] != 0 || peaks[9] != 0.5 {
		t.Fatalf("peaks %v %d %v", peaks, ms, err)
	}
	srv, _, _ := newTestServer(t)
	for _, p := range []string{"/media/studio/sample/tts_missing", "/media/studio/sample/..%2Fx", "/media/studio/other/tts_x"} {
		if rec := do(t, srv.Handler(), "GET", p, nil, nil); rec.Code == http.StatusOK {
			t.Errorf("%s must not be served", p)
		}
	}
}
