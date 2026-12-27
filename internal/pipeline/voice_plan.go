package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/drama"
	"farms/internal/speech"
	"farms/internal/staging"
)

// Ways to speak a narration. auto speaks line by line on this computer and as a whole through the network,
// where every piece is a request and the reading loses its connection at the joints.
const (
	voiceLines = "lines"
	voiceWhole = "whole"
)

const (
	turnPauseMs  = 200 // between two speakers
	plainPauseMs = 200 // after a scene of a story without roles
	maxVoiceRate = 25  // percent, brand, role and length together
)

// voiceLine is one speaker's words in one scene.
type voiceLine struct {
	Scene   int            `json:"scene"`
	Who     string         `json:"who"`
	Tokens  []speech.Token `json:"-"`
	Pairs   [][2]string    `json:"tokens"`
	Rate    int            `json:"rate_pct"`
	PauseMs int            `json:"pause_ms"`
	Key     string         `json:"key"`

	role int // tempo of the role, before the tempo of the brand
}

// voicePlan is everything one narration is made of. Its base is the part of the request all lines share.
type voicePlan struct {
	Mode   string
	Lines  []voiceLine
	Dict   []speech.Entry
	Check  bool
	Beats  []drama.Beat
	base   map[string]any
	guest  map[string]any
	brand  int
	models string
}

// roles lists the step of every scene, for the delivery and the montage.
func (s topicStoryboard) roles() []string {
	out := make([]string, len(s.Scenes))
	for i, sc := range s.Scenes {
		out[i] = sc.Role
	}
	return out
}

// beats is the delivery of the story, empty for a story from before the genres.
func (s topicStoryboard) beats() []drama.Beat {
	text := strings.Join(s.narration(), " ")
	return drama.Plan(s.Genre, s.roles(), staging.Sober(s.Genre, text))
}

func (e *Engine) speechOf(ctx context.Context, brandID string) db.SpeechStyle {
	if e.Store == nil {
		return db.DefaultSpeechStyle()
	}
	style, err := e.Store.GetSpeechStyle(ctx, brandID)
	if err != nil {
		e.warn(nil, "налаштування вимови не прочитано, використано типові", "brand_id", brandID, "err", err)
	}
	return style
}

// planVoice decides how the story is spoken. It calls no engine, so the studio shows the same plan.
func (e *Engine) planVoice(brand db.Brand, sb topicStoryboard, studio db.StudioBrand, style db.SpeechStyle, vadTrim bool) voicePlan {
	voice := brand.VoiceID
	if studio.VoiceID != "" {
		voice = studio.VoiceID
	}
	p := voicePlan{Dict: style.Pronunciation, Check: style.Check, base: e.ttsPayload(studio, vadTrim), brand: studio.VoiceRatePct}
	p.base["language"], p.base["voice"] = brand.Language, voice
	p.base["scenes"], p.base["text"] = sb.narration(), strings.Join(sb.narration(), " ")
	if style.Roles {
		p.Beats = sb.beats()
	}
	talk := false
	for i, sc := range sb.Scenes {
		line := voiceLine{Scene: i + 1, Who: "a", PauseMs: plainPauseMs}
		if i < len(p.Beats) {
			line.role, line.PauseMs = p.Beats[i].RatePct, p.Beats[i].PauseMs
		}
		turns := []staging.Turn{{Who: "a", Text: sc.Narration}}
		if sc.Show != nil && sc.Show.Type == staging.Dialogue {
			turns, talk = sc.Show.Turns, true
		}
		for k, t := range turns {
			next := line
			next.Who, next.Tokens = t.Who, speech.Plan(t.Text, brand.Language, p.Dict)
			if k < len(turns)-1 {
				next.PauseMs = turnPauseMs
			}
			for _, tok := range next.Tokens {
				next.Pairs = append(next.Pairs, [2]string{tok.Screen, tok.Say})
			}
			p.Lines = append(p.Lines, next)
		}
	}
	p.Mode = style.Mode
	if p.Mode == "auto" {
		p.Mode = voiceWhole
		if p.base["provider"] == "local" {
			p.Mode = voiceLines
		}
	}
	if talk {
		p.Mode = voiceLines
		edge, local := e.guestVoices(brand.Language, p.base, voice, style.GuestVoiceID)
		p.guest = map[string]any{"voice": edge, "local_voice": local}
	}
	p.models = modelMark(p.base)
	return p
}

// at sets the final tempo of every line and the keys of their recordings.
func (p *voicePlan) at(rate int) {
	for i := range p.Lines {
		l := &p.Lines[i]
		l.Rate = max(-maxVoiceRate, min(maxVoiceRate, rate+l.role))
		who := map[string]any{"voice": p.base["voice"], "local_voice": p.base["local_voice"]}
		if l.Who == "b" {
			who = p.guest
		}
		raw, _ := json.Marshal([]any{1, l.Who, who, p.base["provider"], p.base["local_engine"], p.base["language"], p.base["vad_trim"],
			p.base["vad_max_pause_ms"], p.base["vad_keep_pause_ms"], p.models, l.Rate, l.Pairs})
		sum := sha256.Sum256(raw)
		l.Key = hex.EncodeToString(sum[:])
	}
}

// payload is the request to the adapter at one tempo of the brand.
func (p *voicePlan) payload(rate int) map[string]any {
	p.at(rate)
	out := maps.Clone(p.base)
	out["rate"], out["voice_mode"], out["lines"] = fmt.Sprintf("%+d%%", rate), p.Mode, p.Lines
	if p.guest != nil {
		out["guest"] = p.guest
	}
	return out
}

// kept reports which lines are already recorded for this video.
func (p *voicePlan) kept(workdir string) []bool {
	out := make([]bool, len(p.Lines))
	for i, l := range p.Lines {
		out[i] = p.Mode == voiceLines && isFile(filepath.Join(workdir, "voice", l.Key+".wav"))
	}
	return out
}

// modelMark changes when a file of a local voice does, so an updated model speaks again.
func modelMark(base map[string]any) string {
	var out []string
	for _, key := range []string{"kokoro_models_dir", "local_models_dir"} {
		dir, _ := base[key].(string)
		list, _ := os.ReadDir(dir)
		for _, f := range list {
			if info, err := f.Info(); err == nil && !f.IsDir() && (strings.HasSuffix(f.Name(), ".onnx") || strings.HasSuffix(f.Name(), ".bin")) {
				out = append(out, fmt.Sprintf("%s:%d:%d", f.Name(), info.Size(), info.ModTime().UnixNano()))
			}
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(out, "|")))
	return hex.EncodeToString(sum[:8])
}

// guestVoices picks the second voice for the network and for this computer. An empty one means that this way
// cannot speak a dialogue.
func (e *Engine) guestVoices(language string, base map[string]any, voice, wanted string) (edge, local string) {
	states := VoiceEngines(e.Root, language)
	options := VoiceOptions(language, states)
	pick := func(engine, host string) string {
		var list []VoiceOption
		tone := ""
		for _, o := range options {
			if o.Engine != engine {
				continue
			}
			if o.ID == host || host == "" && tone == "" {
				host, tone = o.ID, gender(o)
				continue
			}
			list = append(list, o)
		}
		for _, o := range list {
			if o.ID == wanted {
				return o.ID
			}
		}
		for _, o := range list { // two voices are told apart best when they differ in tone
			if gender(o) != tone {
				return o.ID
			}
		}
		if len(list) > 0 {
			return list[0].ID
		}
		return ""
	}
	provider, own := base["provider"], ""
	if id, ok := base["local_voice"].(string); ok {
		own = id
	}
	if provider != "local" {
		host := voice
		if !edgeID.MatchString(host) {
			host = ""
		}
		edge = pick("edge", host)
	}
	if provider != "edge" {
		engine := "piper"
		if base["local_engine"] != "piper" && states["kokoro"].OK && !strings.Contains(own, "-") {
			engine = "kokoro"
		}
		local = pick(engine, own)
	}
	return edge, local
}

func gender(o VoiceOption) string {
	tone, _, _ := strings.Cut(o.Timbre, " ")
	return tone
}

// canTalk reports whether a dialogue of this brand has a second voice.
func (e *Engine) canTalk(ctx context.Context, brandID string) bool {
	brand, err := e.Store.GetBrandByID(ctx, brandID)
	if err != nil {
		return false
	}
	studio := e.studioOf(ctx, brand.ID)
	voice := brand.VoiceID
	if studio.VoiceID != "" {
		voice = studio.VoiceID
	}
	edge, local := e.guestVoices(brand.Language, e.ttsPayload(studio, true), voice, e.speechOf(ctx, brand.ID).GuestVoiceID)
	return edge != "" || local != ""
}
