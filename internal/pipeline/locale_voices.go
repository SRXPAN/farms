package pipeline

import (
	"archive/zip"
	"strings"

	"farms/internal/sanity"
)

// The primary subtag is shared for safety dictionaries, not for speech models.
func speechKey(language string) string {
	tag := strings.ToLower(strings.ReplaceAll(language, "_", "-"))
	if tag == "en-gb" || strings.HasPrefix(tag, "en-gb-") {
		return "en-gb"
	}
	return sanity.NormalizeLang(tag)
}

func extraVoices(key string) []VoiceOption {
	var locale, piper string
	var ids []string
	switch key {
	case "en-gb":
		locale, piper = "en-GB", "Cori"
		ids = []string{"bf_alice", "bf_emma", "bf_isabella", "bf_lily", "bm_daniel", "bm_fable", "bm_george", "bm_lewis", "en-GB-RyanNeural", "en-GB-SoniaNeural"}
	case "fr":
		locale, piper = "fr-FR", "Siwis"
		ids = []string{"ff_siwis", "fr-FR-HenriNeural", "fr-FR-DeniseNeural"}
	case "de":
		locale, piper = "de-DE", "Thorsten"
		ids = []string{"de-DE-ConradNeural", "de-DE-KatjaNeural"}
	default:
		return nil
	}
	var options []VoiceOption
	for _, id := range ids {
		v := VoiceOption{ID: id, Lang: locale, Timbre: "чоловічий"}
		if strings.HasPrefix(id, locale+"-") {
			v.Engine, v.Note, v.Name = "edge", "Edge", strings.TrimPrefix(id, locale+"-")
			if strings.HasPrefix(v.Name, "Sonia") || strings.HasPrefix(v.Name, "Katja") || strings.HasPrefix(v.Name, "Denise") {
				v.Timbre = "жіночий"
			}
		} else {
			v.Engine, v.Note = "kokoro", "Kokoro CPU"
			v.Name = strings.ToUpper(id[3:4]) + id[4:]
			if id[1] == 'f' {
				v.Timbre = "жіночий"
			}
		}
		options = append(options, v)
	}
	return append(options, VoiceOption{ID: piperNames[key], Lang: locale, Name: piper, Engine: "piper", Note: "Piper CPU", Timbre: "офлайн"})
}

// voices-v1.0.bin is a NumPy archive. Reading its central directory needs no tensor library.
func kokoroIDs(path, key string) map[string]bool {
	voices := map[string]bool{}
	z, err := zip.OpenReader(path)
	if err != nil {
		return voices
	}
	defer z.Close()
	prefix := map[string]byte{"en": 'a', "en-gb": 'b', "fr": 'f'}[key]
	for _, f := range z.File {
		id, ok := strings.CutSuffix(f.Name, ".npy")
		if key == "fr" && id != "ff_siwis" {
			continue
		}
		if ok && len(id) > 3 && id[0] == prefix && (id[1] == 'm' || id[1] == 'f') && id[2] == '_' && f.UncompressedSize64 > 0 {
			voices[id] = true
		}
	}
	return voices
}

// VoiceChoice checks the locale and engine as well as availability before storing a voice override.
func VoiceChoice(root, language, engine, id string) bool {
	if id == "" {
		return true
	}
	for _, v := range VoiceOptions(language, VoiceEngines(root, language)) {
		if v.ID == id && (v.Engine == engine || engine == "") {
			return true
		}
	}
	return false
}
