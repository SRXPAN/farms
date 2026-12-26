package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/models"
	"farms/internal/runner"
)

// ArticleExtractor supplies feeds.Poller with the Trafilatura adapter. The engine is built on first use,
// so a poll that promotes nothing costs nothing. It returns nil when the adapter is not installed: pages
// are then not fetched at all and promoted items keep their headline.
func ArticleExtractor(root string, cfg config.Config, store *db.Store, logger *slog.Logger) feeds.ExtractFunc {
	if _, _, err := textAdapter(root, "article_extract"); err != nil {
		return nil
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	var once sync.Once
	var eng *Engine
	var buildErr error
	return func(ctx context.Context, html, sourceURL, fallbackTitle string) (feeds.ArticleContent, error) {
		once.Do(func() { eng, _, buildErr = BuildEngine(context.WithoutCancel(ctx), root, cfg, store, logger) })
		if buildErr != nil {
			return feeds.ArticleContent{}, buildErr
		}
		return eng.extractArticle(ctx, html, sourceURL, fallbackTitle)
	}
}

// extractArticle hands already fetched HTML to the adapter; the adapter itself opens no connection.
func (e *Engine) extractArticle(ctx context.Context, html, sourceURL, fallbackTitle string) (feeds.ArticleContent, error) {
	data, err := e.runTextAdapter(ctx, "article_extract", sourceURL, nil, map[string]any{
		"html": html, "url": sourceURL, "fallback_title": fallbackTitle,
	})
	if err != nil {
		return feeds.ArticleContent{}, err
	}
	return feeds.ArticleContent{Title: strVal(data, "title"), Author: strVal(data, "author"),
		PublishedDate: strVal(data, "published_date"), Text: strVal(data, "extracted_text")}, nil
}

// textAdapter loads the manifest of an optional ingestion adapter that only exchanges JSON. An adapter
// that is not installed is an error here, before uv could try to download its environment.
func textAdapter(root, name string) (models.AdapterManifest, string, error) {
	dir := filepath.Join(root, "adapters", "ingestion", name)
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return manifest, dir, err
	}
	if manifest.Runtime == models.RuntimeUVPython {
		if _, err := os.Stat(filepath.Join(dir, ".venv")); err != nil {
			return manifest, dir, fmt.Errorf("адаптер %s не встановлено: %w", name, err)
		}
	}
	return manifest, dir, nil
}

func (e *Engine) runTextAdapter(ctx context.Context, name, key string, brandID *string, payload map[string]any) (map[string]any, error) {
	manifest, dir, err := textAdapter(e.Root, name)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(key))
	id := name + "_" + hex.EncodeToString(sum[:6])
	workdir := filepath.Join(e.Root, "temp", id)
	defer func() { _ = os.Remove(workdir) }() // created empty by the runner
	out, err := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: id, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: workdir, BrandID: brandID, Payload: payload}})
	if err != nil {
		return nil, err
	}
	if out.CoreErr != "" || out.Result == nil || !out.Result.OK {
		return nil, errors.New("адаптер " + name + ": " + out.ErrorReason)
	}
	return out.Result.Data, nil
}
