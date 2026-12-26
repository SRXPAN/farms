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
	var files []dupes.File
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type().IsRegular() && mediaVideoExts[strings.ToLower(filepath.Ext(d.Name()))] {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				rel = filepath.Base(p)
			}
			files = append(files, dupes.File{Item: dupes.Item{Kind: "video", ID: filepath.ToSlash(rel), Path: p}})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return scanDuplicates(ctx, root, files, 0, frames)
}

// scanDuplicates is the shared end of the library and the folder report.
func scanDuplicates(ctx context.Context, root string, files []dupes.File, missing, frames int) (any, string, error) {
	tc := toolchain.Resolve(root)
	ff, _, err := tc.LookPath("ffmpeg")
	if err != nil {
		return nil, "", errors.New("ffmpeg не знайдено: " + err.Error())
	}
	ffprobe, _, _ := tc.LookPath("ffprobe")
	r, err := dupes.Scan(ctx, files, dupes.Options{FFmpeg: ff, FFprobe: ffprobe, CacheDir: dupes.CacheDir(root), MinFrames: frames})
	if err != nil {
		return nil, "", err
	}
	r.Skipped += missing
	var b strings.Builder
	fmt.Fprintf(&b, "Перевірено файлів: %d · метод %s (без файлу або пошкоджено: %d, нерухома картинка: %d)\n", r.Checked, r.Method, r.Skipped, r.Uniform)
	if r.Pending > 0 {
		fmt.Fprintf(&b, "Ліміт часу: ще не перевірено %d. Повторний запуск продовжить з цього місця.\n", r.Pending)
	}
	for _, p := range r.Pairs {
		fmt.Fprintf(&b, "%s %s ≈ %s · збіг %d з %d кадрів\n", p.A.Kind, p.A.ID, p.B.ID, p.Matches, p.Frames)
	}
	if len(r.Pairs) == 0 {
		b.WriteString("Ймовірних копій не знайдено.\n")
	}
	b.WriteString("Лише звіт: файли не видаляються.\n")
	return r, b.String(), nil
}
