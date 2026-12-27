package pipeline

// VoiceOption describes one selectable voice inside an engine for the brand language.
type VoiceOption struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Lang   string `json:"lang"`
	Timbre string `json:"timbre"`
	Note   string `json:"note"`
}

var voiceCatalog = map[string][]VoiceOption{
	"en": {
		{ID: "af_heart", Name: "Heart", Engine: "kokoro", Lang: "en-US", Timbre: "жіночий · теплий", Note: "Kokoro CPU"},
		{ID: "am_michael", Name: "Michael", Engine: "kokoro", Lang: "en-US", Timbre: "чоловічий · новинний", Note: "Kokoro CPU"},
		{ID: "af_bella", Name: "Bella", Engine: "kokoro", Lang: "en-US", Timbre: "жіночий · енергійний", Note: "Kokoro CPU"},
		{ID: "am_adam", Name: "Adam", Engine: "kokoro", Lang: "en-US", Timbre: "чоловічий · глибокий", Note: "Kokoro CPU"},
		{ID: "en-US-AndrewNeural", Name: "AndrewNeural", Engine: "edge", Lang: "en-US", Timbre: "чоловічий · живий", Note: "Edge"},
		{ID: "en-US-AvaNeural", Name: "AvaNeural", Engine: "edge", Lang: "en-US", Timbre: "жіночий · чіткий", Note: "Edge"},
		{ID: "en-US-BrianNeural", Name: "BrianNeural", Engine: "edge", Lang: "en-US", Timbre: "чоловічий · впевнений", Note: "Edge"},
		{ID: "en_US-lessac-medium", Name: "Lessac", Engine: "piper", Lang: "en-US", Timbre: "жіночий · нейтральний", Note: "Piper CPU"},
	},
	"uk": {
		{ID: "uk-UA-OstapNeural", Name: "OstapNeural", Engine: "edge", Lang: "uk-UA", Timbre: "чоловічий · природний", Note: "Edge"},
		{ID: "uk-UA-PolinaNeural", Name: "PolinaNeural", Engine: "edge", Lang: "uk-UA", Timbre: "жіночий · чистий", Note: "Edge"},
		{ID: "uk_UA-ukrainian_tts-medium", Name: "Лада", Engine: "piper", Lang: "uk-UA", Timbre: "жіночий · офлайн", Note: "Piper CPU"},
		{ID: "uk_UA-ukrainian_tts-medium#mykyta", Name: "Микита", Engine: "piper", Lang: "uk-UA", Timbre: "чоловічий · офлайн", Note: "Piper CPU"},
		{ID: "uk_UA-ukrainian_tts-medium#tetiana", Name: "Тетяна", Engine: "piper", Lang: "uk-UA", Timbre: "жіночий · офлайн", Note: "Piper CPU"},
	},
	"pl": {
		{ID: "pl-PL-MarekNeural", Name: "MarekNeural", Engine: "edge", Lang: "pl-PL", Timbre: "чоловічий · динамічний", Note: "Edge"},
		{ID: "pl-PL-ZofiaNeural", Name: "ZofiaNeural", Engine: "edge", Lang: "pl-PL", Timbre: "жіночий · м’який", Note: "Edge"},
		{ID: "pl_PL-darkman-medium", Name: "Darkman", Engine: "piper", Lang: "pl-PL", Timbre: "чоловічий · офлайн", Note: "Piper CPU"},
	},
	"es": {
		{ID: "es-ES-AlvaroNeural", Name: "AlvaroNeural", Engine: "edge", Lang: "es-ES", Timbre: "чоловічий · виразний", Note: "Edge"},
		{ID: "es-ES-ElviraNeural", Name: "ElviraNeural", Engine: "edge", Lang: "es-ES", Timbre: "жіночий · яскравий", Note: "Edge"},
		{ID: "es_ES-sharvard-medium", Name: "Sharvard", Engine: "piper", Lang: "es-ES", Timbre: "чоловічий · офлайн", Note: "Piper CPU"},
	},
}

// VoiceOptions returns selectable voices for the brand language filtered by engine availability.
func VoiceOptions(language string, states map[string]EngineState) []VoiceOption {
	lang := speechKey(language)
	list, ok := voiceCatalog[lang]
	if !ok {
		list = extraVoices(lang)
	}
	out := make([]VoiceOption, 0, len(list))
	for _, v := range list {
		if st, exists := states[v.Engine]; exists && (!st.OK || st.available != nil && !st.available[v.ID]) {
			continue
		}
		out = append(out, v)
	}
	return out
}
