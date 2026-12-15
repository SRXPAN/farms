package publisher

import (
	"context"
	"errors"
	"fmt"

	"farms/internal/db"
	"farms/internal/devices"
)

func (s Service) deviceReady(ctx context.Context, a db.PublisherAccount) error {
	if _, err := s.Config.AndroidPublisher(); err != nil {
		return err
	}
	if a.DeviceID == "" {
		return errors.New("акаунт adb_android не прив'язано до пристрою")
	}
	dev, err := s.Store.GetDevice(ctx, a.DeviceID)
	if err != nil {
		return fmt.Errorf("пристрій %s не знайдено", a.DeviceID)
	}
	if dev.Status != "ONLINE" {
		return fmt.Errorf("пристрій %s (%s) у статусі %s", dev.Label, dev.Serial, dev.Status)
	}
	return nil
}

func (s Service) publishADB(ctx context.Context, a db.PublisherAccount, p db.PublicationDetail, vis string) (string, error) {
	if err := s.deviceReady(ctx, a); err != nil {
		return "", err
	}
	content, err := s.prepareContent(ctx, a, p)
	if err != nil {
		return "", err
	}
	pkg := a.AppPackage
	if pkg == "" {
		pkg = db.DefaultAppPackage(p.Platform)
	}

	claimed, err := s.Store.ClaimDelivery(ctx, p.Publication, vis, "adb-"+p.ID, s.now())
	if err != nil || !claimed {
		return "", errors.New("публікація вже зайнята або чекає повтору")
	}

	commit := func(ctx context.Context) error {
		current, err := s.Store.PublisherAccount(ctx, a.ID)
		if err != nil {
			return err
		}
		if err = s.allowed(ctx, current, p.Publication, 0); err != nil {
			return err
		}
		return s.Store.MarkPublicationCommitPoint(ctx, p.ID, s.now())
	}

	svc := devices.Service{
		Root:    s.Root,
		Store:   s.Store,
		Config:  s.Config,
		Bot:     s.Bot,
		Execute: s.executeADB,
		Now:     s.now,
	}
	outcome, runErr := svc.Publish(ctx, devices.PublishRequest{
		PublicationID: p.ID,
		AccountID:     a.ID,
		AccountHandle: a.Handle,
		DeviceID:      a.DeviceID,
		Platform:      p.Platform,
		AppPackage:    pkg,
		Visibility:    vis,
		VideoPath:     content.video,
		Title:         content.title,
		Description:   content.description,
		Commit:        commit,
	})

	if outcome.HardwarePaused {
		_ = s.Store.RevertAndroidHardwarePause(
			context.WithoutCancel(ctx),
			p.ID, a.DeviceID, outcome.Reason, outcome.BatteryPct, outcome.TemperatureC, s.now(),
		)
		return "", runErr
	}

	if outcome.State == "" && runErr != nil {
		// Device became busy/offline or failed before completion.
		_ = s.Store.FinishAndroid(
			context.WithoutCancel(ctx),
			p.ID, a.ID, a.DeviceID, "ACTION_REQUIRED", "", outcome.Screenshot, runErr.Error(), vis,
			outcome.BatteryPct, outcome.TemperatureC, s.now(),
		)
		return "", runErr
	}

	state := outcome.State
	if runErr != nil || (state != "PUBLISHED" && state != "DRAFT_UPLOADED") {
		state = "ACTION_REQUIRED"
		outcome.Link = ""
	}
	if err = s.Store.FinishAndroid(
		context.WithoutCancel(ctx),
		p.ID, a.ID, a.DeviceID, state, outcome.Link, outcome.Screenshot, outcome.Reason, vis,
		outcome.BatteryPct, outcome.TemperatureC, s.now(),
	); err != nil {
		return "", err
	}
	if state == "ACTION_REQUIRED" {
		if runErr != nil {
			return "", runErr
		}
		return "", errors.New(outcome.Reason)
	}
	return state, nil
}
