package pipeline

import (
	"context"
	"farms/internal/components"
	"farms/internal/config"
	"farms/internal/db"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"farms/internal/sanity"
)

var piperNames = map[string]string{
	"en-gb": "en_GB-cori-medium", "fr": "fr_FR-siwis-medium",
	"de": "de_DE-thorsten-medium", "pl": "pl_PL-darkman-medium", "es": "es_ES-sharvard-medium",
	"uk": "uk_UA-ukrainian_tts-medium", "en": "en_US-lessac-medium",
}
var edgeID = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}-[A-Za-z0-9]+Neural$`)

// ValidateTopicLanguage is cheap enough for the start of a UI action and an auto slot.
// An installed copy without its parts is stopped here too, before the first request to a model.
func ValidateTopicLanguage(ctx context.Context, o PassOptions, t db.Topic) error {
	if err := components.MissingBase(o.Root); err != nil {
		return err
	}
	brand, err := o.Store.GetBrandByID(ctx, t.BrandID)
	if err != nil {
		return err
	}
	if brand.Language != t.Language {
		return fmt.Errorf("мова теми не збігається з мовою бренду")
	}
	gate, err := sanity.LoadDir(filepath.Join(o.Root, "config"))
	if err != nil {
		return fmt.Errorf("перевірте мовні файли конфігурації")
	}
	return (&Engine{Config: o.Config, Root: o.Root, Sanity: gate}).checkLanguage(t.Language, brand.VoiceID, true)
}

// Edge may work without a local model. A local-only request must fail before spending tokens.
func (e *Engine) checkLanguage(language, voice string, spoken bool) error {
	key := speechKey(language)
	if !e.Sanity.Supports(language) {
		return fmt.Errorf("мова %s не має повного набору stopwords, refusals та blacklist", language)
	}
	if !spoken {
		return nil
	}
	name := piperNames[key]
	if name == "" || (voice != "" && (!edgeID.MatchString(voice) || speechKey(voice) != key)) {
		return fmt.Errorf("перевірте мову %s і голос Edge для бренду", language)
	}
	if e.Config.TTSProvider == "edge" || e.Config.TTSProvider == "auto" || VoiceEngines(e.Root, language)["kokoro"].OK {
		return nil
	}
	for _, ext := range []string{".onnx", ".onnx.json"} {
		info, err := os.Stat(filepath.Join(e.Root, "tools", "models", "piper", name+ext))
		if err != nil && components.Managed(e.Root) {
			return components.MissingVoice(language)
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("немає локальної моделі %s%s для %s. Встановіть Piper або явно задайте TTS_PROVIDER=edge без резерву", name, ext, language)
		}
	}
	return nil
}

// OwnVoice names how a ready text will be read in a language: by a model on this PC, by the online voice, or not at all.
func OwnVoice(root string, cfg config.Config, language string) string {
	engines := VoiceEngines(root, language)
	switch {
	case cfg.TTSProvider != "edge" && (engines["kokoro"].OK || engines["piper"].OK):
		return "local"
	case cfg.TTSProvider != "local" && piperNames[speechKey(language)] != "":
		return "online"
	}
	return ""
}
