package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"farms/internal/speech"
)

// SpeechStyle is how a brand speaks (0038).
type SpeechStyle struct {
	Pronunciation []speech.Entry `json:"pronunciation"`
	GuestVoiceID  string         `json:"guest_voice_id"` // second voice of a dialogue, empty picks one
	Mode          string         `json:"voice_mode"`     // auto, lines or whole
	Roles         bool           `json:"voice_roles"`    // tempo and pauses follow the role of a scene
	Check         bool           `json:"voice_check"`    // control transcription by the local Whisper
}

// SpeechKeys are the settings SetSpeechStyle owns.
var SpeechKeys = []string{"pronunciation", "guest_voice_id", "voice_mode", "voice_roles", "voice_check"}

// DefaultSpeechStyle matches the column defaults of migration 0038.
func DefaultSpeechStyle() SpeechStyle {
	return SpeechStyle{Pronunciation: []speech.Entry{}, Mode: "auto", Roles: true}
}

func (v SpeechStyle) checked() (SpeechStyle, error) {
	if !slices.Contains([]string{"auto", "lines", "whole"}, v.Mode) {
		return v, errors.New("невідомий режим озвучки")
	}
	if len(v.GuestVoiceID) > 96 {
		return v, errors.New("некоректний ідентифікатор голосу")
	}
	v.GuestVoiceID = strings.TrimSpace(v.GuestVoiceID)
	var err error
	v.Pronunciation, err = speech.CheckDict(v.Pronunciation)
	return v, err
}

// With merges the given keys and checks the result. An empty patch changes nothing.
func (v SpeechStyle) With(patch json.RawMessage) (SpeechStyle, error) {
	if len(patch) == 0 {
		return v, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(patch, &fields) == nil && fields["pronunciation"] != nil {
		v.Pronunciation = nil // a list is replaced, never merged row by row
	}
	if json.Unmarshal(patch, &v) != nil {
		return v, errors.New("некоректні налаштування озвучки")
	}
	return v.checked()
}

// GetSpeechStyle returns the saved settings or the defaults.
func (s *Store) GetSpeechStyle(ctx context.Context, brandID string) (SpeechStyle, error) {
	return readSpeech(ctx, s.reader, brandID)
}

func readSpeech(ctx context.Context, reader studioReader, brandID string) (SpeechStyle, error) {
	out, dict := DefaultSpeechStyle(), ""
	err := reader.QueryRowContext(ctx, `SELECT pronunciation, guest_voice_id, voice_mode, voice_roles, voice_check
 FROM studio_brand_settings WHERE brand_id=?`, brandID).Scan(&dict, &out.GuestVoiceID, &out.Mode, &out.Roles, &out.Check)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSpeechStyle(), nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(dict), &out.Pronunciation)
	}
	if err != nil {
		return DefaultSpeechStyle(), err
	}
	return out, nil
}

// patchSpeech merges the given keys inside the transaction of the studio, so two editors keep both changes.
func patchSpeech(ctx context.Context, c *sql.Conn, brandID string, patch json.RawMessage, now time.Time) error {
	v, err := readSpeech(ctx, c, brandID)
	if err != nil {
		return err
	}
	if v, err = v.With(patch); err != nil {
		return err
	}
	var one int
	err = c.QueryRowContext(ctx, `SELECT 1 FROM studio_brand_settings WHERE brand_id=?`, brandID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		err = writeStudio(ctx, c, brandID, DefaultStudioBrand(), now)
	}
	if err != nil {
		return err
	}
	dict, err := json.Marshal(v.Pronunciation)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `UPDATE studio_brand_settings SET pronunciation=?, guest_voice_id=?, voice_mode=?, voice_roles=?,
 voice_check=?, updated_at=? WHERE brand_id=?`, string(dict), v.GuestVoiceID, v.Mode, v.Roles, v.Check, FormatTime(now), brandID)
	return err
}
