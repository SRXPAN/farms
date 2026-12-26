package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"farms/internal/llm"
	"farms/internal/monetize"
)

const voiceCheckpointFile = "voice_checkpoint.json"

// voiceCheckpoint lets every rebuild with the same text and voice settings reuse the narration and
// its word timings. Cleaning temp/ removes it together with the audio.
type voiceCheckpoint struct {
	Key   string         `json:"key"`
	Rate  int            `json:"rate"`
	Audio string         `json:"audio_sha256"`
	Words string         `json:"words_sha256"`
	Data  map[string]any `json:"data"`
}

// voiceKey covers everything the narration depends on: text, language, voice, provider, tempo, VAD.
func voiceKey(payload map[string]any, p monetize.Preset, schema string) string {
	raw, _ := json.Marshal([]any{payload, p.ID, p.MinVoiceSec, p.MaxVoiceSec, schema})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// loadVoice returns the saved TTS result only when the key matches and both files are intact.
func loadVoice(workdir, key string) (map[string]any, int, bool) {
	raw, err := os.ReadFile(filepath.Join(workdir, voiceCheckpointFile))
	var c voiceCheckpoint
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Key != key {
		return nil, 0, false
	}
	audio, aErr := voiceFileSum(workdir, strVal(c.Data, "audio_path"))
	words, wErr := voiceFileSum(workdir, strVal(c.Data, "words_path"))
	if aErr != nil || wErr != nil || audio != c.Audio || words != c.Words {
		return nil, 0, false
	}
	return c.Data, c.Rate, true
}

func saveVoice(workdir, key string, rate int, data map[string]any) error {
	c := voiceCheckpoint{Key: key, Rate: rate, Data: data}
	var err error
	if c.Audio, err = voiceFileSum(workdir, strVal(data, "audio_path")); err != nil {
		return err
	}
	if c.Words, err = voiceFileSum(workdir, strVal(data, "words_path")); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return llm.WriteAtomic(filepath.Join(workdir, voiceCheckpointFile), raw)
}

func voiceFileSum(workdir, path string) (string, error) {
	if rel, err := filepath.Rel(workdir, path); err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("файл озвучки поза робочою текою")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
