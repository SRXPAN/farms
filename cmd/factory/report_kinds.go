package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"farms/internal/db"
)

// reportFlags registers the options of one report kind.
func reportFlags(kind string, fs *flag.FlagSet) map[string]*string {
	return map[string]*string{}
}

func buildReport(ctx context.Context, kind string, store *db.Store, root string, extra map[string]*string, args []string) (any, string, error) {
	switch kind {
	case "ocr":
		r, err := store.ShotOCRAgreement(ctx)
		return r, ocrText(r), err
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
