package publisher

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/meta"
)

// metaClient abstracts Meta Graph API operations for unit tests and live runs.
type metaClient interface {
	Create(ctx context.Context, videoURL, caption string) (string, error)
	Status(ctx context.Context, containerID string) (string, error)
	Publish(ctx context.Context, containerID string) (string, error)
	User() string
	Username(ctx context.Context) (string, error)
	Reach(ctx context.Context, videoURL string, size int64) error
}

func (s Service) metaFor(platform string) (metaClient, error) {
	if s.metaFactory != nil {
		return s.metaFactory(platform)
	}
	return meta.New(s.Config, platform)
}

// metaVideoURL resolves the HTTPS video URL required by Meta Graph API.
// Uses META_MEDIA_BASE_URL/<publication_id>/video.mp4 when configured.
func (s Service) metaVideoURL(p db.PublicationDetail) (string, error) {
	base, _ := s.Config.LookupSecret("META_MEDIA_BASE_URL")
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return "", errors.New("адресу сховища відео для Meta не задано: META_MEDIA_BASE_URL")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("META_MEDIA_BASE_URL має бути валідним HTTPS URL")
	}
	return base + "/" + p.ID + "/video.mp4", nil
}

// A private override also blocks a pending Meta poll, which can publish on this tick.
func metaPublic(override, slot, account string) bool {
	if slot != "" && slot != "public" {
		return false
	}
	if override != "" {
		return override == "public"
	}
	return account == "public"
}

// publishMeta drives the non-blocking 3-step Meta Graph API cycle (Create -> Status -> Publish)
// across scheduler ticks without blocking other channels while Meta transcodes the container.
func (s Service) publishMeta(ctx context.Context, a db.PublisherAccount, p db.PublicationDetail) (string, error) {
	if err := s.Store.OnlyOfficial(ctx, a.Platform, a.ID); err != nil {
		return "", err
	}
	client, err := s.metaFor(a.Platform)
	if err != nil {
		return "", err
	}
	now := s.now()
	mc, exists, err := s.Store.GetMetaContainer(ctx, p.ID)
	if err != nil {
		return "", err
	}

	if exists && mc.Status != "IN_PROGRESS" {
		reason := "Перервано відправку Meta. Перевірте результат вручну"
		if err := s.Store.FinishMetaPublication(ctx, p.ID, "", mc.Status, "ACTION_REQUIRED", reason, now); err != nil {
			return "", err
		}
		return "", errors.New(reason)
	}
	if !exists {
		containerID, err := s.handOver(ctx, client, a, p)
		if err != nil {
			return "", s.hold(ctx, a, p, err)
		}
		if err := s.Store.SaveMetaContainer(ctx, p.ID, containerID, "IN_PROGRESS", now.Add(2*time.Minute), now); err != nil {
			return "", err
		}
		// Check status once immediately in case Meta already finished fast; otherwise poll next tick.
		mc = db.MetaContainer{PublicationID: p.ID, ContainerID: containerID, Status: "IN_PROGRESS"}
	}

	status, err := client.Status(ctx, mc.ContainerID)
	if err != nil {
		saveErr := s.Store.SaveMetaContainer(context.WithoutCancel(ctx), p.ID, mc.ContainerID, "IN_PROGRESS", now.Add(3*time.Minute), now)
		if errors.Is(err, meta.ErrKey) || errors.Is(err, meta.ErrDenied) {
			s.notify(ctx, "publisher:"+a.ID, "ACTION_REQUIRED · "+a.Handle+" · "+err.Error())
		}
		return "", errors.Join(fmt.Errorf("Meta Status: %w", err), saveErr)
	}
	switch status {
	case "IN_PROGRESS":
		return "IN_PROGRESS", s.Store.SaveMetaContainer(context.WithoutCancel(ctx), p.ID, mc.ContainerID, "IN_PROGRESS", now.Add(2*time.Minute), now)
	case "ERROR", "EXPIRED":
		reason := "Meta контейнер завершився зі статусом " + status
		saveErr := s.Store.FinishMetaPublication(context.WithoutCancel(ctx), p.ID, "", status, "ACTION_REQUIRED", reason, now)
		s.notify(ctx, "publisher:"+a.ID, "ACTION_REQUIRED · Meta "+status+" · "+a.ID+" · "+p.ID)
		return "", errors.Join(errors.New(reason), saveErr)
	case "PUBLISHED":
		if err := s.Store.FinishMetaPublication(context.WithoutCancel(ctx), p.ID, mc.ContainerID, "PUBLISHED", "PUBLISHED", "", now); err != nil {
			return "", err
		}
		s.clear(p.ID)
		s.notify(ctx, "posted:"+p.ID, "PUBLISHED · Meta · "+a.ID+" · "+p.ID)
		return "PUBLISHED", nil
	case "FINISHED":
		if err := s.Store.BeginMetaSubmit(ctx, p.ID, mc.ContainerID, now); err != nil {
			return "", err
		}
		mediaID, err := client.Publish(ctx, mc.ContainerID)
		if err != nil {
			saveErr := s.Store.FinishMetaPublication(context.WithoutCancel(ctx), p.ID, "", "ERROR", "ACTION_REQUIRED", "Meta Publish: "+err.Error(), now)
			s.notify(ctx, "publisher:"+a.ID, "ACTION_REQUIRED · Meta Publish · "+a.ID+" · "+p.ID)
			return "", errors.Join(fmt.Errorf("Meta Publish: %w", err), saveErr)
		}
		if err := s.Store.FinishMetaPublication(context.WithoutCancel(ctx), p.ID, mediaID, "PUBLISHED", "PUBLISHED", "", now); err != nil {
			return "", err
		}
		s.clear(p.ID)
		s.notify(ctx, "posted:"+p.ID, "PUBLISHED · Meta · "+a.ID+" · "+p.ID)
		return "PUBLISHED", nil
	default:
		return "", fmt.Errorf("невідомий статус Meta: %s", status)
	}
}
