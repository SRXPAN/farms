package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/staging"
)

// renderLock acquires GPU_LOCK when AMF hardware encoding is selected so FFmpeg AMF and local
// LM Studio never contend for VRAM/GPU on AMD RX 6600 XT; libx264/NVENC use CPU_RENDER_POOL.
func renderLock(cfgEncoder, detectedEncoder string) orchestrator.LockKey {
	enc := strings.ToLower(strings.TrimSpace(cfgEncoder))
	if enc == "" || enc == "auto" {
		enc = strings.ToLower(strings.TrimSpace(detectedEncoder))
	}
	if enc == "h264_amf" {
		return orchestrator.GPULock()
	}
	return orchestrator.CPURenderLock()
}

type segment struct {
	ShotID     string
	ShotPath   string
	DurationMs int64
	SourceMs   int64
	Scene      int
	Label      string // what the viewer is told about the picture
	Year       string
	Show       *staging.Show // nil for the videos before the plan of the show
}

// renderTopicVariant voices a MUTATED topic storyboard with the configured TTS provider, cuts scenes on spoken word
// boundaries and renders the multi_scene montage. Failures follow the normal variant state machine.
func (e *Engine) renderTopicVariant(ctx context.Context, bootID string, v db.Variant, sum *RunSummary) {
	ctx = db.Leased(ctx, bootID)
	claimed, err := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "MUTATED", "RENDERING", bootID, e.now())
	if err != nil || !claimed {
		return
	}
	fail := func(code models.CoreErrorCode, reason string) {
		_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "RENDERING", code, reason, e.now())
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || len(sb.Scenes) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
		fail(models.CoreErrInvalidMedia, "сторіборд теми пошкоджений (scenes/shot_ids)")
		return
	}
	workdir := filepath.Join(e.Root, "temp", db.TopicSourceID(sb.TopicID), v.ID)

	preset, err := e.Store.VariantPreset(ctx, v.ID)
	if err != nil {
		fail(models.CoreErrTransient, err.Error())
		return
	}
	if err := e.checkEvidence(ctx, v.ID, sb); err != nil {
		fail(evidenceFailure(err), err.Error())
		return
	}
	park := func(reason string) {
		raw, _ := json.Marshal(sb)
		if err := e.Store.ParkVideo(ctx, v.ID, string(raw), reason, e.now()); err != nil {
			fail(models.CoreErrTransient, err.Error())
		}
		e.warn(sum, "ролик чекає на автора", "variant_id", v.ID, "reason", reason)
	}
	host, who, hosted, artErr := e.artPlan(ctx, v, sb)
	if artErr != nil {
		park(artErr.Error())
		return
	}
	if why := sb.stageGap(hosted && drawable(who), func() bool { return e.canTalk(ctx, v.BrandID) }); why != "" {
		park(why)
		return
	}
	voice, code, reason := e.voiceStory(ctx, v, sb, workdir, preset, sum)
	if code != "" {
		fail(code, reason)
		return
	}
	repairs := repairsOf(v)
	var segments []segment
	var used []string
	var sErr error
	if sb.directed() {
		segments, used, sErr = e.fitToVoice(ctx, v, &sb, voice.spans, repairs.rejected())
	} else {
		segments, used, sErr = e.topicSegments(ctx, v.ID, sb, voice.spans, workdir, repairs.rejected())
	}
	if gap := (footageGap{}); errors.As(sErr, &gap) {
		park(gap.reason)
		return
	}
	if ctx.Err() != nil || errors.Is(sErr, errScoutDown) {
		fail(models.CoreErrTransient, sErr.Error())
		return
	}
	if sErr != nil {
		fail(models.CoreErrInvalidMedia, sErr.Error())
		return
	}

	edit, scenes := montage(segments, voice, sb.ScriptModel, v.Language)
	media, mErr := e.Store.GetBrandMediaSettings(ctx, v.BrandID)
	if mErr != nil {
		media = db.BrandMediaSettings{VADTrim: true, Music: true, Memes: true, Overlays: true}
	}
	studio := e.studioOf(ctx, v.BrandID)
	var sounds []string // both kinds need a confirmed file and the switch of the brand
	if media.Music && studio.MusicVolumePct > 0 {
		sounds = append(sounds, "music")
	}
	if host.AutoSFX && len(scenes) > 1 {
		sounds = append(sounds, "sfx")
	}
	if edit.Audio, err = audioassets.Choose(e.Root, v.ID, sounds, e.platformsOf(ctx, v.BrandID)...); err != nil {
		e.warn(sum, "пропущено непідтверджене аудіо", "err", err)
	}
	montage := e.montageOf(ctx, v.BrandID)
	encoder := studioEncoder(e.renderEncoder(v), montage)
	extras := montageExtras(montage)
	repairs.shrink(extras)
	for k, val := range map[string]any{
		"mode": "multi_scene", "scenes": scenes, "audio_path": voice.audioPath, "words_path": voice.wordsPath,
		"hook_text": sb.HookText, "project_root": e.Root, "ffmpeg_encoder": encoder,
		"detected_encoder": e.Hardware.VideoEncoder, "language": v.Language, "voice_lufs": repairs.lufs(studio.VoiceLUFS),
	} {
		extras[k] = val
	}
	for _, a := range edit.Audio {
		extras[a.Kind+"_path"] = a.Path
		extras[a.Kind+"_sha256"] = a.SHA256
		if a.Kind == "music" {
			extras["music_volume"], extras["ducking"] = float64(studio.MusicVolumePct)/100, studio.Ducking
			edit.MusicPct, edit.Ducking = &studio.MusicVolumePct, &studio.Ducking
		}
	}
	if media.Memes {
		if meme, ok := audioassets.ChooseMeme(e.Root, v.ID); ok {
			extras["memes_path"] = meme.Path
			extras["memes_sha256"] = meme.SHA256
		}
	}
	if media.Overlays {
		if overlay, ok := audioassets.ChooseOverlay(e.Root, v.ID); ok {
			extras["overlays_path"] = overlay.Path
			extras["overlays_sha256"] = overlay.SHA256
		}
	}
	hostExtras(extras, host, who, hosted, sb, voice.spans)
	e.stageExtras(extras, who, hosted, sb)
	voice.report.turns(extras)
	renderDir := filepath.Join(e.Root, "adapters", "renderer", "ffmpeg_stable_ts")
	renderManifest, err := runner.LoadManifest(filepath.Join(renderDir, "adapter.json"))
	if err != nil {
		fail(models.CoreErrTransient, err.Error())
		return
	}
	bID := v.BrandID
	out, err := e.Runner.Execute(ctx, runner.Call{Manifest: renderManifest, AdapterDir: renderDir,
		Locks: []orchestrator.LockKey{renderLock(encoder, e.Hardware.VideoEncoder)},
		Request: models.AdapterRequest{JobID: db.TopicSourceID(sb.TopicID), Stage: models.StageRenderer, SchemaVersion: "1.1",
			Workdir: workdir, BrandID: &bID, Payload: extras}})
	if err != nil && out.CoreErr == models.CoreErrNeedsHuman && sb.planned() { // a scheme that cannot be read, or a broken scene
		park(out.ErrorReason)
		return
	}
	if err != nil {
		fail(coreOr(out.CoreErr), out.ErrorReason)
		return
	}
	rendered := floatVal(out.Result.Data, "duration_sec")
	if rendered <= 0 {
		rendered = voice.seconds
	}
	edit.Encoder = strVal(out.Result.Data, "encoder_used")
	edit.RenderedMS = int64(rendered*1000 + 0.5)
	if raw, err := json.Marshal(out.Result.Data["scene_ms"]); err == nil {
		var lengths []int64
		if json.Unmarshal(raw, &lengths) == nil {
			edit.moveCuts(lengths)
		}
	}
	edit.Drift = edit.drift(voice.spans)
	if raw, err := json.Marshal(out.Result.Data["captions"]); err == nil {
		_ = json.Unmarshal(raw, &edit.Captions)
	}
	if placed, ok := out.Result.Data["overlays_ms"]; ok {
		raw, _ := json.Marshal(placed)
		_ = json.Unmarshal(raw, &edit.OverlaysMS)
	}
	if out.Result.Data["mascot"] == true {
		edit.Mascot, edit.MascotSide = who.ID, host.Side
	}
	if edit.HostProblem = strVal(out.Result.Data, "mascot_problem"); edit.HostProblem != "" {
		e.warn(sum, "відео змонтовано без маскота", "variant_id", v.ID, "reason", edit.HostProblem)
	}
	edit.Layout = layoutOf(out.Result.Data)
	if sb.planned() {
		if why := edit.staged(sb, out.Result.Data); why != "" { // the video lacks what it was made for
			park(why)
			return
		}
		if err := e.artCredits(ctx, v, sb, &edit, who, out.Result.Data); err != nil {
			park(err.Error())
			return
		}
	}
	edit.PunchIns = int(floatVal(out.Result.Data, "punch_ins"))
	if sErr := e.Store.SaveRenderManifest(ctx, v.ID, strVal(out.Result.Data, "video_path"),
		strVal(out.Result.Data, "cover_path"), rendered, edit.encode(), e.now(), used...); sErr != nil {
		fail(models.CoreErrTransient, "не збережено монтаж і використання шотів")
		e.warn(sum, "не вдалося зберегти рендер теми", "variant_id", v.ID, "err", sErr)
		return
	}
	sum.VariantsRendered++
}

func coreOr(code models.CoreErrorCode) models.CoreErrorCode {
	if code == "" {
		return models.CoreErrTransient
	}
	return code
}

// platformsOf lists where the videos of a brand may go, for music licensed for one platform only.
func (e *Engine) platformsOf(ctx context.Context, brandID string) []string {
	accounts, _ := e.Store.ListAccounts(ctx, brandID)
	var out []string
	for _, a := range accounts {
		out = append(out, a.Platform)
	}
	return out
}
