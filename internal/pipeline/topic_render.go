package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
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
}

// renderTopicVariant voices a MUTATED topic storyboard with the configured TTS provider, cuts scenes on spoken word
// boundaries and renders the multi_scene montage. Failures follow the normal variant state machine.
func (e *Engine) renderTopicVariant(ctx context.Context, bootID string, v db.Variant, sum *RunSummary) {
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
	voice, code, reason := e.voiceStory(ctx, v, sb, workdir, preset, sum)
	if code != "" {
		fail(code, reason)
		return
	}
	segments, used, sErr := e.topicSegments(ctx, v.ID, sb, voice.spans)
	if sErr != nil {
		fail(models.CoreErrInvalidMedia, sErr.Error())
		return
	}

	edit, scenes := montage(segments, voice, sb.ScriptModel)
	media, mErr := e.Store.GetBrandMediaSettings(ctx, v.BrandID)
	if mErr != nil {
		media = db.BrandMediaSettings{VADTrim: true, Music: true, Memes: true, Overlays: true}
	}
	studio := e.studioOf(ctx, v.BrandID)
	if media.Music && studio.MusicVolumePct > 0 {
		edit.Audio, err = audioassets.Choose(e.Root, v.ID, len(scenes) > 1)
		if err != nil {
			e.warn(sum, "пропущено непідтверджене аудіо", "err", err)
		}
	}
	montage := e.montageOf(ctx, v.BrandID)
	encoder := studioEncoder(e.renderEncoder(v), montage)
	extras := montageExtras(montage)
	for k, val := range map[string]any{
		"mode": "multi_scene", "scenes": scenes, "audio_path": voice.audioPath, "words_path": voice.wordsPath,
		"hook_text": sb.HookText, "project_root": e.Root, "ffmpeg_encoder": encoder,
		"detected_encoder": e.Hardware.VideoEncoder, "voice_lufs": studio.VoiceLUFS,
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
	if placed, ok := out.Result.Data["overlays_ms"]; ok {
		raw, _ := json.Marshal(placed)
		_ = json.Unmarshal(raw, &edit.OverlaysMS)
	}
	if sErr := e.Store.SaveRenderManifest(ctx, v.ID, strVal(out.Result.Data, "video_path"),
		strVal(out.Result.Data, "cover_path"), rendered, edit.encode(), e.now(), used...); sErr != nil {
		fail(models.CoreErrTransient, "не збережено монтаж і використання шотів")
		e.warn(sum, "не вдалося зберегти рендер теми", "variant_id", v.ID, "err", sErr)
		return
	}
	sum.VariantsRendered++
}

// topicSegments turns scene spans into shot segments. A scene longer than its shot is continued
// with further clean shots not used elsewhere in this video (instead of a long visible loop).
func (e *Engine) topicSegments(ctx context.Context, variant string, sb topicStoryboard, spans []span) ([]segment, []string, error) {
	pool, err := e.Store.EditorialShots(ctx, sb.TopicID, variant)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]db.TopicShot, len(pool))
	for _, sh := range pool {
		byID[sh.ID] = sh
	}
	inVideo := map[string]bool{}
	for _, id := range sb.ShotIDs {
		inVideo[id] = true
	}
	spare := make([]db.TopicShot, 0, len(pool))
	for _, sh := range pool {
		if !inVideo[sh.ID] {
			spare = append(spare, sh)
		}
	}
	var segs []segment
	var used []string
	take := func(sh db.TopicShot, ms int64, scene int) {
		segs = append(segs, segment{Scene: scene, SourceMs: sh.DurationMs, ShotID: sh.ID, ShotPath: sh.FilePath, DurationMs: ms})
		used = append(used, sh.ID)
	}
	for i, sp := range spans {
		sh, ok := byID[sb.ShotIDs[i]]
		if !ok { // shot deleted or marked bad after the storyboard was written
			if len(spare) == 0 {
				return nil, nil, fmt.Errorf("шот сцени %d більше недоступний, а запасних чистих шотів немає", i+1)
			}
			sh, spare = spare[0], spare[1:]
		}
		remaining := sp.EndMs - sp.StartMs
		for remaining > 0 {
			chunk := min(remaining, max(sh.DurationMs, minSegmentMs))
			if remaining-chunk < minSegmentMs || len(spare) == 0 {
				chunk = remaining // short tail or no spare shots: let the renderer loop this shot
			}
			take(sh, chunk, i+1)
			remaining -= chunk
			if remaining > 0 {
				sh, spare = spare[0], spare[1:]
			}
		}
	}
	return segs, used, nil
}

func coreOr(code models.CoreErrorCode) models.CoreErrorCode {
	if code == "" {
		return models.CoreErrTransient
	}
	return code
}
