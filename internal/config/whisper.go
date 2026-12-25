package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	// WhisperBackendFasterWhisper is the default CPU int8 (or optional CUDA) transcription route.
	WhisperBackendFasterWhisper = "faster_whisper"
	// WhisperBackendVulkan runs whisper.cpp with Vulkan acceleration strictly under GPU_LOCK.
	WhisperBackendVulkan = "whisper_cpp_vulkan"
)

// WhisperConfig holds optional transcription backend settings (OSS #6).
type WhisperConfig struct {
	Backend   string
	Binary    string
	ModelPath string
}

// Whisper resolves and validates WHISPER_BACKEND, WHISPER_CPP_PATH, and WHISPER_CPP_MODEL.
func (c Config) Whisper() (WhisperConfig, error) {
	cfg := WhisperConfig{Backend: WhisperBackendFasterWhisper}
	if raw, ok := c.LookupSecret("WHISPER_BACKEND"); ok {
		b := strings.ToLower(strings.TrimSpace(raw))
		switch b {
		case "", WhisperBackendFasterWhisper:
			cfg.Backend = WhisperBackendFasterWhisper
		case WhisperBackendVulkan:
			cfg.Backend = WhisperBackendVulkan
		default:
			return cfg, fmt.Errorf("WHISPER_BACKEND має бути %s або %s, отримано %q",
				WhisperBackendFasterWhisper, WhisperBackendVulkan, raw)
		}
	}
	if raw, ok := c.LookupSecret("WHISPER_CPP_PATH"); ok && strings.TrimSpace(raw) != "" {
		cfg.Binary = filepath.Clean(strings.TrimSpace(raw))
	}
	if raw, ok := c.LookupSecret("WHISPER_CPP_MODEL"); ok && strings.TrimSpace(raw) != "" {
		cfg.ModelPath = filepath.Clean(strings.TrimSpace(raw))
	}
	return cfg, nil
}
