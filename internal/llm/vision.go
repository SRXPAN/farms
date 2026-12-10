package llm

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Image is an inline picture for multimodal (Vision) prompts, e.g. a contact sheet of shots.
type Image struct {
	MIME string
	Data []byte
}

// ImageFromFile loads a JPEG/PNG for a Vision prompt.
func ImageFromFile(path string) (Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Image{}, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return Image{MIME: "image/jpeg", Data: data}, nil
	case ".png":
		return Image{MIME: "image/png", Data: data}, nil
	default:
		return Image{}, fmt.Errorf("непідтримуваний формат зображення %s", path)
	}
}

// imagesDigest folds image bytes into the LLM cache key, so a re-cut contact sheet is re-tagged.
func imagesDigest(images []Image) string {
	if len(images) == 0 {
		return ""
	}
	h := sha256.New()
	for _, img := range images {
		h.Write([]byte(img.MIME))
		h.Write(img.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// messageContent is a plain string for text prompts and OpenAI-style content parts
// (text + data:image/...;base64 image_url) for Vision prompts.
func messageContent(prompt string, images []Image) any {
	if len(images) == 0 {
		return prompt
	}
	parts := []map[string]any{{"type": "text", "text": prompt}}
	for _, img := range images {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data)},
		})
	}
	return parts
}
