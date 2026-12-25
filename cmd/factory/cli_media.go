package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"farms/internal/dupes"
	"farms/internal/toolchain"
)

var mediaVideoExts = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".webm": true,
}

func runMedia(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "duplicates-report" {
		_, _ = fmt.Fprintln(stderr, "Використання: factory media duplicates-report [--root .] [--dir <path>] [--frames 8] [--json]")
		return 2
	}
	fs := flag.NewFlagSet("media duplicates-report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія проєкту")
	dir := fs.String("dir", "", "папка з відео для перевірки (без БД)")
	framesFlag := fs.Int("frames", 8, "кадрів на файл (4..32)")
	asJSON := fs.Bool("json", false, "вивести результат у форматі JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *framesFlag < 4 || *framesFlag > 32 {
		_, _ = fmt.Fprintln(stderr, "--frames: від 4 до 32")
		return 2
	}
	ctx := context.Background()
	var (
		data any
		text string
		err  error
	)
	if strings.TrimSpace(*dir) != "" {
		data, text, err = dirDuplicatesReport(ctx, *root, *dir, *framesFlag)
	} else {
		store, _, oerr := openMigratedStore(ctx, *root, filepath.Join(*root, "data", "factory.db"), false)
		if oerr != nil {
			_, _ = fmt.Fprintln(stderr, oerr)
			return 1
		}
		defer store.Close()
		data, text, err = dupesReport(ctx, store, *root, strconv.Itoa(*framesFlag))
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(data); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprint(stdout, text)
	return 0
}

// dirDuplicatesReport scans a directory for duplicate videos without deleting anything (OSS #9).
func dirDuplicatesReport(ctx context.Context, root, dir string, frames int) (any, string, error) {
	tc := toolchain.Resolve(root)
	ff, _, err := tc.LookPath("ffmpeg")
	if err != nil {
		return nil, "", errors.New("ffmpeg не знайдено: " + err.Error())
	}
	ffprobe, _, _ := tc.LookPath("ffprobe")
	sigAvailable := dupes.HasSignatureFilter(ctx, ff)

	var files []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if mediaVideoExts[strings.ToLower(filepath.Ext(d.Name()))] {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}

	prints := map[dupes.Item][]uint64{}
	methods := map[string]int{}
	skipped := 0
	for _, p := range files {
		dur, derr := dupes.ProbeDuration(ctx, ffprobe, ff, p)
		if derr != nil || dur <= 0 {
			skipped++
			continue
		}
		h, method, ferr := dupes.FingerprintWithFallback(ctx, ff, p, frames, dur)
		if ferr != nil {
			skipped++
			continue
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			rel = filepath.Base(p)
		}
		prints[dupes.Item{Kind: "video", ID: filepath.ToSlash(rel), Path: p}] = h
		methods[method]++
	}
	pairs := dupes.Find(prints)
	var b strings.Builder
	fmt.Fprintf(&b, "Перевірено файлів: %d (пропущено: %d, фільтр signature: %v)\n", len(prints), skipped, sigAvailable)
	for _, p := range pairs {
		fmt.Fprintf(&b, "%s ≈ %s · збіг %d з %d кадрів\n", p.A.ID, p.B.ID, p.Matches, p.Frames)
	}
	if len(pairs) == 0 {
		b.WriteString("Ймовірних копій не знайдено.\n")
	}
	b.WriteString("Лише звіт: файли не видаляються.\n")
	return map[string]any{
		"dir":              dir,
		"signature_filter": sigAvailable,
		"checked":          len(prints),
		"skipped":          skipped,
		"methods":          methods,
		"pairs":            pairs,
	}, b.String(), nil
}
