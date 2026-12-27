package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/toolchain"
)

// ---------- render manifest shared by voice, render and qc ----------

type studioManifest struct {
	Encoder    string     `json:"encoder"`
	Engine     string     `json:"tts_engine"`
	Voice      string     `json:"voice"`
	Rate       int        `json:"requested_rate_pct"`
	Seconds    float64    `json:"tts_seconds"`
	ExpectedMs int64      `json:"expected_ms"`
	VADPauseMs int        `json:"vad_pause_ms"`
	VADCuts    [][2]int64 `json:"vad_cuts"`
	Audio      []struct {
		Kind string `json:"kind"`
	} `json:"audio_assets"`
	Cuts []struct {
		Shot  string `json:"shot_id"`
		Scene int    `json:"scene"`
		Start int64  `json:"start_ms"`
		End   int64  `json:"end_ms"`
		Loop  bool   `json:"loop"`
		Thumb string `json:"thumb,omitempty"`
	} `json:"cuts"`
	Music      *int                `json:"music_volume_pct,omitempty"`
	Ducking    *bool               `json:"ducking,omitempty"`
	OverlaysMS map[string][2]int64 `json:"overlays_ms,omitempty"`
	TrimmedMs  int64               `json:"vad_trimmed_ms,omitempty"`
	HookShown  bool                `json:"hook,omitempty"`
	RenderedMs int64               `json:"rendered_ms,omitempty"`
	Captions   json.RawMessage     `json:"captions,omitempty"`
	Beats      json.RawMessage     `json:"beats,omitempty"`
	DriftMs    int64               `json:"drift_ms,omitempty"`
}

func manifestOf(v db.VariantView) studioManifest {
	var m studioManifest
	_ = json.Unmarshal([]byte(v.RenderManifest), &m)
	return m
}

func (s *Server) studioRender(ctx context.Context, sc studioScope, out *studioNode) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	media, err := s.opts.Store.GetBrandMediaSettings(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	cfg, _ := s.loadConfig()
	out.Settings = map[string]any{"music": media.Music, "memes": media.Memes, "overlays": media.Overlays,
		"music_volume_pct": st.MusicVolumePct, "ducking": st.Ducking,
		"preview_video": st.PreviewVideo, "preview_voice": st.PreviewVoice, "safe_zone": st.SafeZone}
	out.Caps = map[string]any{"encoder": cfg.FFMPEGEncoder, "assets": audioassets.Count(s.opts.Root)}
	list, err := s.studioVideos(ctx, sc.Brand.ID, "", 1, false)
	if err != nil {
		return err
	}
	out.Input = map[string]any{"assets": out.Caps["assets"]}
	data := map[string]any{"last": nil}
	if len(list) > 0 {
		v := list[0]
		m := manifestOf(v)
		voice := s.recording(ctx, v)
		out.Input["audio_kind"] = voice.Kind
		out.Input["audio_ms"] = voice.DurationMs
		out.Input["peaks"] = voice.Peaks
		if voice.Kind == "narration" {
			out.Input["narration"] = voice.Audio
		}
		if len(m.Cuts) == 0 {
			out.Input["first_frame"] = s.firstFrame(ctx, deref(v.VideoPath))
		}
		for i, cut := range m.Cuts {
			m.Cuts[i].Thumb = s.studioThumb(ctx, cut.Shot)
		}
		var hook struct {
			TopicID string   `json:"topic_id"`
			Hook    string   `json:"hook_text"`
			ShotIDs []string `json:"shot_ids"`
		}
		_ = json.Unmarshal([]byte(v.ScriptJSON), &hook)
		topicID := hook.TopicID
		if topicID == "" && strings.HasPrefix(v.SourceID, "src_top_") {
			topicID = strings.TrimPrefix(v.SourceID, "src_")
		}
		if len(m.Cuts) == 0 && len(hook.ShotIDs) > 0 {
			// A storyboard supplies real images, never inferred edit positions.
			thumbs := []string{}
			for _, id := range hook.ShotIDs[:min(12, len(hook.ShotIDs))] {
				if src := s.studioThumb(ctx, id); src != "" {
					thumbs = append(thumbs, src)
				}
			}
			out.Input["story_thumbs"] = thumbs
		}
		data["last"] = map[string]any{"variant_id": v.ID, "topic_id": topicID, "story_revision": pipeline.StoryRevision(v), "remount": pipeline.RemountRevision(v),
			"status": v.Status, "duration_sec": v.DurationSec, "manifest": m, "hook": hook.Hook,
			"video": "/media/variant/" + v.ID + "/video", "cover": s.coverURL(v), "has_subs": s.preview(v).Subs}
	}
	out.Output = data
	return nil
}

func (s *Server) videoURL(v db.VariantView) string {
	if !s.available(deref(v.VideoPath)) {
		return ""
	}
	return "/media/variant/" + v.ID + "/video"
}

func (s *Server) coverURL(v db.VariantView) string {
	if !s.available(deref(v.CoverPath)) {
		return ""
	}
	return "/media/variant/" + v.ID + "/cover"
}

func (s *Server) studioThumb(ctx context.Context, id string) string {
	if !models.IsValidSafeID(id) {
		return ""
	}
	sh, err := s.opts.Store.GetTopicShot(ctx, id)
	if err != nil || !s.available(sh.ThumbPath) {
		return ""
	}
	return "/media/shot/" + id + "/thumb"
}

// A cover can be taken a second into the clip and decorated. Decode frame zero for the QC meter.
func (s *Server) firstFrame(ctx context.Context, video string) string {
	path, err := s.safeProjectPath(video)
	if err != nil || video == "" {
		return ""
	}
	layout := toolchain.Resolve(s.opts.Root)
	bin, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-v", "error", "-i", path, "-an", "-frames:v", "1",
		"-vf", "scale=180:320:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-f", "image2pipe", "-")
	cmd.Env = layout.Env(nil)
	data, err := cmd.Output()
	if err != nil || len(data) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}

// The opening title is a separate ASS layer. Read its actual end, even for an older render.
func (s *Server) hookDuration(video string) int64 {
	path, err := s.safeProjectPath(filepath.Join(filepath.Dir(video), "subs.ass"))
	if err != nil {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	lines := bufio.NewScanner(io.LimitReader(f, 256<<10))
	for lines.Scan() {
		if !strings.HasPrefix(lines.Text(), "Dialogue:") {
			continue
		}
		fields := strings.SplitN(lines.Text(), ",", 5)
		if len(fields) != 5 || strings.TrimSpace(fields[3]) != "Hook" || strings.TrimSpace(fields[1]) != "0:00:00.00" {
			continue
		}
		if end, err := time.Parse("15:04:05.00", strings.TrimSpace(fields[2])); err == nil {
			return end.Sub(time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)).Milliseconds()
		}
	}
	return 0
}

// ---------- qc ----------

func (s *Server) studioQC(ctx context.Context, sc studioScope, variantID string, out *studioNode) error {
	policy, err := s.opts.Store.PolicyFor(ctx, sc.Brand.ID, "")
	if err != nil && sc.Brand.ID != "" {
		return err
	}
	rules, err := s.opts.Store.GetEditorRules(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	out.Settings = map[string]any{"auto_approve_policy": policy.Approve, "auto_editor": rules.Auto}
	list, err := s.studioVideos(ctx, sc.Brand.ID, "", 12, true)
	if err != nil {
		return err
	}
	items := make([]map[string]any, len(list))
	pick := -1
	for i, v := range list {
		items[i] = map[string]any{"variant_id": v.ID, "status": v.Status, "qc_status": v.QCStatus, "cover": s.coverURL(v), "updated_at": v.UpdatedAt}
		if v.ID == variantID || pick < 0 && variantID == "" {
			pick = i
		}
	}
	out.Input = map[string]any{"items": items}
	data := map[string]any{"selected": nil}
	if pick >= 0 {
		v := list[pick]
		var report map[string]any
		_ = json.Unmarshal([]byte(v.QCReport), &report)
		if len(report) == 0 {
			report = map[string]any{"duration_sec": v.DurationSec}
		}
		review, err := pipeline.OpenReview(ctx, s.opts.Store, v)
		if err != nil {
			return err
		}
		data["selected"] = map[string]any{"variant_id": v.ID, "status": v.Status, "qc_status": v.QCStatus, "report": report, "review": review,
			"cover": s.coverURL(v), "first_frame": s.firstFrame(ctx, deref(v.VideoPath)), "video": s.videoURL(v), "expected_ms": manifestOf(v).ExpectedMs}
	}
	out.Output = data
	return nil
}
