package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/regions"
	"farms/internal/speech"
	"farms/internal/toolchain"
)

const peakBuckets = 480

// voiceView is the last narration of a brand as the studio draws it.
type voiceView struct {
	VariantID  string     `json:"variant_id"`
	Engine     string     `json:"engine"`
	Voice      string     `json:"voice"`
	RatePct    int        `json:"rate_pct"`
	DurationMs int64      `json:"duration_ms"`
	VADPauseMs int        `json:"vad_pause_ms,omitempty"`
	TrimmedMs  int64      `json:"trimmed_ms"`
	VADCuts    [][2]int64 `json:"vad_cuts"`
	Peaks      []float64  `json:"peaks"`
	Audio      string     `json:"audio"`
	Kind       string     `json:"kind"` // narration, mix, or metadata
	VADKnown   bool       `json:"vad_known"`
	LUFS       *float64   `json:"lufs,omitempty"`
}

func (s *Server) studioVoice(ctx context.Context, sc studioScope, out *studioNode) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	media, err := s.opts.Store.GetBrandMediaSettings(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	cfg, _ := s.loadConfig()
	engStates := pipeline.VoiceEngines(s.opts.Root, sc.Brand.Language)
	style, err := s.opts.Store.GetSpeechStyle(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	out.Settings = map[string]any{"pronunciation": style.Pronunciation, "guest_voice_id": style.GuestVoiceID, "voice_mode": style.Mode,
		"voice_roles": style.Roles, "voice_check": style.Check, "tts_engine": st.TTSEngine, "voice_id": st.VoiceID, "voice_rate_pct": st.VoiceRatePct,
		"vad_pause_ms": st.VADPauseMs, "vad_keep_pause_ms": st.VADKeepPauseMs, "voice_lufs": st.VoiceLUFS, "vad_trim": media.VADTrim}
	out.Caps = map[string]any{"provider": cfg.TTSProvider, "language": sc.Brand.Language, "voice": sc.Brand.VoiceID,
		"engines": engStates, "voices": pipeline.VoiceOptions(sc.Brand.Language, engStates), "reads": speech.Reads(sc.Brand.Language)}
	script, voice, err := s.latestVoice(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	out.Input = map[string]any{"sample": pipeline.SampleText(sc.Brand.Language), "script": script}
	out.Output = map[string]any{"last": voice}
	return nil
}

// narrationPath is where topic_render leaves the narration of a variant: WAV from the local
// engines, MP3 from Edge.
func (s *Server) narrationPath(v db.VariantView) string {
	if !models.IsValidSafeID(v.SourceID) || !models.IsValidSafeID(v.ID) {
		return ""
	}
	dir := filepath.Join(s.opts.Root, "temp", v.SourceID, v.ID)
	if p := filepath.Join(dir, "narration.mp3"); s.available(p) {
		return p
	}
	return filepath.Join(dir, "narration.wav")
}

// handleStudioAudio serves a narration by variant ID or a studio sample by its own ID, never by path.
func (s *Server) handleStudioAudio(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !models.IsValidSafeID(id) {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	var p string
	switch kind {
	case "voice", "mix":
		v, err := s.opts.Store.GetVariantView(r.Context(), id)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if kind == "mix" {
			s.serveMix(w, r, s.mediaPath(r.Context(), v, deref(v.VideoPath), "video.mp4"))
			return
		}
		p = s.narrationPath(v)
	case "sample":
		p = pipeline.SamplePath(s.opts.Root, id)
	default:
		http.Error(w, "unknown media kind", http.StatusBadRequest)
		return
	}
	ctype := "audio/wav"
	if filepath.Ext(p) == ".mp3" {
		ctype = "audio/mpeg"
	}
	s.serveProjectFile(w, r, p, ctype)
}

type ttsPreviewRequest struct {
	BrandID        string  `json:"brand_id"`
	Language       string  `json:"language"` // a brand that is not made yet: the voice of this language with the usual settings
	Saved          bool    `json:"saved"`    // the voice the brand has, without the settings of a form
	TTSEngine      string  `json:"tts_engine"`
	VoiceID        string  `json:"voice_id"`
	VoiceRatePct   int     `json:"voice_rate_pct"`
	VADPauseMs     int     `json:"vad_pause_ms"`
	VADKeepPauseMs int     `json:"vad_keep_pause_ms"`
	VoiceLUFS      float64 `json:"voice_lufs"`
	VADTrim        bool    `json:"vad_trim"`
	SampleText     string  `json:"sample_text"`
	// One line of a story: who says it, at which tempo of its role, with the unsaved dictionary.
	Guest   bool            `json:"guest"`
	RatePct int             `json:"rate_pct"`
	Speech  json.RawMessage `json:"speech"`
}

type ttsPreview struct {
	ID         string     `json:"id"`
	Audio      string     `json:"audio"`
	Engine     string     `json:"engine"`
	Voice      string     `json:"voice"`
	DurationMs int64      `json:"duration_ms"`
	TrimmedMs  int64      `json:"trimmed_ms"`
	VADCuts    [][2]int64 `json:"vad_cuts"`
	Peaks      []float64  `json:"peaks"`
	Fallbacks  []string   `json:"fallbacks,omitempty"`
	LUFS       *float64   `json:"lufs,omitempty"`
	Said       []saidWord `json:"said,omitempty"`    // words the voice reads otherwise than they are written
	Missing    []string   `json:"missing,omitempty"` // words the voice did not confirm
}

// handleTTSPreview speaks a short sample with unsaved settings. It never touches a variant.
func (s *Server) handleTTSPreview(w http.ResponseWriter, r *http.Request) {
	var req ttsPreviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	preview, err := s.speakSample(r.Context(), req)
	if err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) speakSample(ctx context.Context, req ttsPreviewRequest) (ttsPreview, error) {
	var out ttsPreview
	sc, err := s.studioScope(ctx, "voice", "", req.BrandID)
	if err != nil {
		return out, err
	}
	if req.BrandID == "" && req.Language != "" {
		if !slices.ContainsFunc(firstRunMarkets(), func(m regions.Region) bool { return m.Locale == req.Language }) {
			return out, errors.New("для цієї мови немає голосу")
		}
		sc.Brand = db.Brand{Language: req.Language}
	} else if sc.Brand.ID == "" {
		return out, errors.New("спершу додайте бренд")
	}
	opts := db.DefaultStudioBrand()
	if req.Saved && sc.Brand.ID != "" {
		if opts, err = s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID); err != nil {
			return out, err
		}
		req.TTSEngine, req.VoiceID, req.VoiceRatePct = opts.TTSEngine, opts.VoiceID, opts.VoiceRatePct
		req.VADPauseMs, req.VADKeepPauseMs, req.VoiceLUFS = opts.VADPauseMs, opts.VADKeepPauseMs, opts.VoiceLUFS
	}
	opts.TTSEngine, opts.VoiceID, opts.VoiceRatePct, opts.VADPauseMs = req.TTSEngine, req.VoiceID, req.VoiceRatePct, req.VADPauseMs
	if opts.VADPauseMs == 0 {
		opts.VADPauseMs = db.DefaultStudioBrand().VADPauseMs
	}
	if req.VADKeepPauseMs != 0 {
		opts.VADKeepPauseMs = req.VADKeepPauseMs
	}
	if req.VoiceLUFS != 0 {
		opts.VoiceLUFS = req.VoiceLUFS
	}
	if len([]rune(req.SampleText)) > 280 {
		return out, errors.New("тестова фраза не може перевищувати 280 символів")
	}
	if err := opts.Validate(); err != nil {
		return out, err
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return out, err
	}
	if !pipeline.VoiceChoice(s.opts.Root, sc.Brand.Language, opts.TTSEngine, opts.VoiceID) {
		return out, errors.New("голос недоступний для цієї мови або рушія")
	}
	style, err := s.opts.Store.GetSpeechStyle(ctx, sc.Brand.ID)
	if err != nil {
		return out, err
	}
	if style, err = style.With(req.Speech); err != nil {
		return out, err
	}
	sample, err := pipeline.SpeakSample(ctx, s.opts.Root, cfg, s.opts.Store, s.opts.Logger, pipeline.SampleOrder{Brand: sc.Brand, Studio: opts,
		Speech: style, VADTrim: req.VADTrim, Text: req.SampleText, Guest: req.Guest, RatePct: max(-15, min(15, req.RatePct))})
	if err != nil {
		return out, err
	}
	peaks, ms, err := s.audioPeaks(ctx, sample.AudioPath)
	if err != nil {
		return out, errors.New("семпл озвучки не прочитано")
	}
	if sample.Cuts == nil {
		sample.Cuts = [][2]int64{}
	}
	lufsVal := opts.VoiceLUFS
	return ttsPreview{ID: sample.ID, Audio: "/media/studio/sample/" + sample.ID, Engine: sample.Engine, Voice: sample.Voice, DurationMs: ms,
		TrimmedMs: sample.TrimmedMs, VADCuts: sample.Cuts, Peaks: peaks, Fallbacks: sample.Fallbacks, LUFS: &lufsVal,
		Said: saidWords(sample.Tokens), Missing: sample.Missing}, nil
}

// wavPeaks reads a PCM WAV and returns the loudest absolute sample of each bucket, 0..1.
func wavPeaks(path string, buckets int) ([]float64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 96<<20))
	if err != nil {
		return nil, 0, err
	}
	return pcmPeaks(data, buckets)
}

func pcmPeaks(data []byte, buckets int) ([]float64, int64, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("не WAV")
	}
	var format, channels, bits uint16
	var rate uint32
	var pcm []byte
	for pos := 12; pos+8 <= len(data); {
		id, size := string(data[pos:pos+4]), int(binary.LittleEndian.Uint32(data[pos+4:pos+8]))
		body := data[pos+8 : min(len(data), pos+8+size)]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, 0, errors.New("пошкоджений WAV")
			}
			format, channels = binary.LittleEndian.Uint16(body[0:2]), binary.LittleEndian.Uint16(body[2:4])
			rate, bits = binary.LittleEndian.Uint32(body[4:8]), binary.LittleEndian.Uint16(body[14:16])
			if format == 0xFFFE && len(body) >= 26 {
				format = binary.LittleEndian.Uint16(body[24:26])
			}
		case "data":
			pcm = body
		}
		pos += 8 + size + size%2
	}
	width := int(bits / 8)
	if channels == 0 || rate == 0 || width == 0 || !(format == 1 && width == 2 || format == 3 && width == 4) {
		return nil, 0, errors.New("непідтримуваний WAV")
	}
	frame := width * int(channels)
	frames := len(pcm) / frame
	if frames == 0 {
		return []float64{}, 0, nil
	}
	peaks := make([]float64, min(buckets, frames))
	for i := 0; i < frames; i++ {
		var v float64
		at := i * frame
		if format == 1 {
			v = math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[at:])))) / 32768
		} else {
			v = math.Abs(float64(math.Float32frombits(binary.LittleEndian.Uint32(pcm[at:]))))
		}
		b := i * len(peaks) / frames
		peaks[b] = max(peaks[b], min(1, v))
	}
	for i, v := range peaks {
		peaks[i] = math.Round(v*1000) / 1000
	}
	return peaks, int64(frames) * 1000 / int64(rate), nil
}

// audioPeaks reads WAV directly and decodes anything else (Edge MP3) to 8 kHz mono PCM first.
func (s *Server) audioPeaks(ctx context.Context, path string) ([]float64, int64, error) {
	path, pathErr := s.safeProjectPath(path)
	if pathErr != nil {
		return nil, 0, pathErr
	}
	if filepath.Ext(path) == ".wav" {
		return wavPeaks(path, peakBuckets)
	}
	layout := toolchain.Resolve(s.opts.Root)
	ffmpeg, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-i", path, "-map", "0:a:0", "-vn", "-t", "240", "-ac", "1", "-ar", "8000", "-f", "wav", "-")
	cmd.Env = layout.Env(nil)
	raw, err := cmd.Output()
	if err != nil {
		return nil, 0, err
	}
	return pcmPeaks(raw, peakBuckets)
}
