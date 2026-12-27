package server

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"farms/internal/db"
)

type canvasVideo struct {
	ID        string `json:"id"`
	BrandID   string `json:"brand_id"`
	TopicID   string `json:"topic_id,omitempty"`
	AccountID string `json:"account_id,omitempty"`
	Title     string `json:"title"`
	Thumbnail string `json:"thumbnail"`
	Stage     string `json:"stage"`
	Label     string `json:"label"`
	Previous  string `json:"previous,omitempty"`
	HasVideo  bool   `json:"has_video"`
	UpdatedAt string `json:"updated_at"`
}

func canvasStage(h db.CanvasHead) (stage, label, previous string) {
	switch h.Status {
	case "MUTATING":
		return "script", "Сценарій", "Кадри"
	case "MUTATED":
		if h.Held {
			return "script", "Чернетка", "Кадри"
		}
		return "voice", "Озвучка", "Сценарій"
	case "RENDERING":
		if !h.Voiced && strings.HasPrefix(h.SourceID, "src_top_") {
			return "voice", "Озвучка", "Сценарій"
		}
		return "render", "Монтаж", "Озвучка"
	case "RENDERED", "VALIDATING":
		return "qc", "Якість", "Монтаж"
	case "REVIEW_BUFFER":
		return "qc", "На перевірці", "Монтаж"
	case "READY":
		switch h.Publication {
		case "EXPORTED":
			return "outbox", "Вручну", "Монтаж"
		case "PUBLISHED":
			return "publish", "Опубліковано", "Монтаж"
		case "DRAFT_UPLOADED":
			return "publish", "У чернетках", "Монтаж"
		case "ACTION_REQUIRED", "FAILED", "NEEDS_HUMAN", "QUARANTINE":
			return "publish", "Потрібна дія", "Монтаж"
		case "PUBLISHING":
			return "publish", "Публікація", "Монтаж"
		case "SCHEDULED":
			return "publish", "Заплановано", "Монтаж"
		}
		if h.Mode == "manual_outbox" {
			return "outbox", "Вручну", "Монтаж"
		}
		return "qc", "Готово", "Монтаж"
	case "FAILED", "QUARANTINE", "NEEDS_HUMAN":
		return "error", "Потрібна дія", ""
	}
	// A row without a text is not a draft: nobody has written it yet.
	return "script", "Чекає сценарію", ""
}

func (s *Server) canvasVideos(ctx context.Context, thumbs map[string][]string) (*canvasVideo, map[string]*canvasVideo, error) {
	heads, err := s.opts.Store.CanvasHeads(ctx)
	if err != nil {
		return nil, nil, err
	}
	var missing []string
	for _, h := range heads {
		if h.Publication != "" && (!s.available(h.Video) || !s.available(h.Cover)) {
			missing = append(missing, h.ID)
		}
	}
	dirs, err := s.packageDirs(ctx, missing)
	if err != nil {
		return nil, nil, err
	}
	var active *canvasVideo
	byBrand := make(map[string]*canvasVideo, len(heads))
	for _, h := range heads {
		var script struct {
			TopicID string `json:"topic_id"`
			Hook    string `json:"hook_text"`
			Angle   string `json:"angle_title"`
		}
		_ = json.Unmarshal([]byte(h.Script), &script)
		if script.TopicID == "" && strings.HasPrefix(h.SourceID, "src_top_") {
			script.TopicID = strings.TrimPrefix(h.SourceID, "src_")
		}
		v := &canvasVideo{ID: h.ID, BrandID: h.BrandID, TopicID: script.TopicID, AccountID: h.Account, UpdatedAt: h.UpdatedAt}
		v.Stage, v.Label, v.Previous = canvasStage(h)
		for _, t := range []string{script.Hook, script.Angle, strings.TrimPrefix(h.SourceTitle, "Тема: "), "Ролик"} {
			if title := strings.TrimSpace(t); title != "" {
				v.Title = title
				break
			}
		}
		dir := dirs[h.ID]
		v.HasVideo = dir != "" || s.available(h.Video)
		if s.available(h.Cover) || dir != "" && s.available(filepath.Join(dir, "cover.jpg")) {
			v.Thumbnail = "/media/variant/" + h.ID + "/cover"
		} else if shots := thumbs[v.TopicID]; len(shots) > 0 {
			v.Thumbnail = shots[0]
		}
		if active == nil {
			active = v
		}
		byBrand[h.BrandID] = v
	}
	return active, byBrand, nil
}
