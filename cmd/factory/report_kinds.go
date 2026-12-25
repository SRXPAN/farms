package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"farms/internal/db"
	"farms/internal/dupes"
	"farms/internal/outbox"
	"farms/internal/toolchain"
	"farms/internal/vmaf"
)

// reportFlags registers the options of one report kind.
func reportFlags(kind string, fs *flag.FlagSet) map[string]*string {
	out := map[string]*string{}
	if kind == "vmaf" {
		out["encoders"] = fs.String("encoders", "libx264,h264_amf", "кодери через кому")
	}
	if kind == "dupes" {
		out["frames"] = fs.String("frames", "8", "кадрів на файл")
	}
	return out
}

func buildReport(ctx context.Context, kind string, store *db.Store, root string, extra map[string]*string, args []string) (any, string, error) {
	switch kind {
	case "ocr":
		r, err := store.ShotOCRAgreement(ctx)
		return r, ocrText(r), err
	case "vmaf":
		return vmafReport(ctx, root, *extra["encoders"], args)
	case "dupes":
		return dupesReport(ctx, store, root, *extra["frames"])
	}
	return nil, "", errors.New("невідомий звіт: " + kind)
}

func ocrText(r db.OCRAgreement) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PP-OCR: перевірено %d з %d шотів\n", r.ScannedShots, r.TotalShots)
	labels := make([]string, 0, len(r.Labels))
	for k := range r.Labels {
		labels = append(labels, k)
	}
	sort.Strings(labels)
	for _, k := range labels {
		fmt.Fprintf(&b, "  %-9s %d\n", k, r.Labels[k])
	}
	fmt.Fprintf(&b, "Ручні вердикти: %d (без перевірки детектора %d)\n", r.Manual, r.Unscanned)
	fmt.Fprintf(&b, "  брак, детектор бачив текст   %d\n  брак, детектор чистий        %d\n", r.BadWithText, r.BadClear)
	fmt.Fprintf(&b, "  добрий, детектор бачив текст %d (хибна тривога)\n  добрий, детектор чистий      %d\n", r.GoodWithText, r.GoodClear)
	if r.Manual < 100 {
		fmt.Fprintf(&b, "Для приймання потрібно 100 ручних вердиктів, зараз %d.\n", r.Manual)
	}
	return b.String()
}

// vmafReport re-encodes one master per encoder with the renderer's settings (OSS #8).
func vmafReport(ctx context.Context, root, encoders string, args []string) (any, string, error) {
	if len(args) != 1 {
		return nil, "", errors.New("factory report vmaf [--encoders libx264,h264_amf] <master.mp4>")
	}
	ff, _, err := toolchain.Resolve(root).LookPath("ffmpeg")
	if err != nil {
		return nil, "", err
	}
	work := filepath.Join(root, "temp", "vmaf")
	res, err := vmaf.Compare(ctx, ff, args[0], work, strings.Split(encoders, ","))
	if err != nil {
		return nil, "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-12s %8s %10s %6s\n", "кодер", "час, с", "розмір, КБ", "VMAF")
	for _, r := range res {
		if r.Error != "" {
			fmt.Fprintf(&b, "%-12s %s\n", r.Encoder, r.Error)
			continue
		}
		fmt.Fprintf(&b, "%-12s %8.1f %10d %6.1f\n", r.Encoder, r.Seconds, r.Bytes/1024, r.VMAF)
	}
	b.WriteString("Еталон — сам мастер. Без справжнього еталона VMAF не відхиляє ролики автоматично.\n")
	return res, b.String(), nil
}

// dupesReport fingerprints finished videos and long donors and lists probable copies (OSS #9).
func dupesReport(ctx context.Context, store *db.Store, root, framesFlag string) (any, string, error) {
	frames, err := strconv.Atoi(framesFlag)
	if err != nil || frames < 4 || frames > 32 {
		return nil, "", errors.New("--frames: від 4 до 32")
	}
	ff, _, err := toolchain.Resolve(root).LookPath("ffmpeg")
	if err != nil {
		return nil, "", err
	}
	media, err := store.ReportMedia(ctx)
	if err != nil {
		return nil, "", err
	}
	// After temp/ cleanup a finished video survives only in its Outbox package (like the gallery).
	var ids []string
	for _, m := range media {
		if m.Kind == "video" {
			ids = append(ids, m.ID)
		}
	}
	packages := map[string]string{}
	if pubs, err := store.ListVariantPackages(ctx, ids); err == nil {
		for _, p := range pubs {
			if dir, _, _, err := outbox.PackageDir(root, p); err == nil && packages[p.VariantID] == "" {
				packages[p.VariantID] = filepath.Join(dir, "video.mp4")
			}
		}
	}
	prints, skipped := map[dupes.Item][]uint64{}, 0
	for _, m := range media {
		path := m.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if _, err := os.Stat(path); err != nil && packages[m.ID] != "" {
			path = packages[m.ID]
		}
		if _, err := os.Stat(path); err != nil || m.DurationSec <= 0 {
			skipped++
			continue
		}
		h, err := dupes.Fingerprint(ctx, ff, path, frames, m.DurationSec)
		if err != nil {
			skipped++
			continue
		}
		prints[dupes.Item{Kind: m.Kind, ID: m.ID, Path: path}] = h
	}
	pairs := dupes.Find(prints)
	var b strings.Builder
	fmt.Fprintf(&b, "Перевірено файлів: %d (пропущено без файлу або тривалості: %d)\n", len(prints), skipped)
	for _, p := range pairs {
		fmt.Fprintf(&b, "%s %s ≈ %s · збіг %d з %d кадрів\n", p.A.Kind, p.A.ID, p.B.ID, p.Matches, p.Frames)
	}
	if len(pairs) == 0 {
		b.WriteString("Ймовірних копій не знайдено.\n")
	}
	b.WriteString("Лише звіт: файли не видаляються.\n")
	return map[string]any{"checked": len(prints), "skipped": skipped, "pairs": pairs}, b.String(), nil
}
