package mapgen

import (
	"bufio"
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// rootOnlyDirs are runtime/artefact directories ignored only directly under the repository
// root (mirrors the anchored /outbox/, /temp/ ... rules in .gitignore), so packages such as
// internal/outbox are still mapped.
var rootOnlyDirs = map[string]bool{
	"bin":     true,
	"data":    true,
	"outbox":  true,
	"temp":    true,
	"logs":    true,
	"backups": true,
	"tools":   true,
}

// anyLevelDirs are junk directories ignored at any depth.
var anyLevelDirs = map[string]bool{
	".git":             true,
	".cache":           true,
	"node_modules":     true,
	".venv":            true,
	"__pycache__":      true,
	".pytest_cache":    true,
	".ruff_cache":      true,
	"browser_profiles": true,
}

// skipDir reports whether the directory at path (named name) must be excluded from scans.
func skipDir(root, path, name string) bool {
	if anyLevelDirs[name] {
		return true
	}
	return rootOnlyDirs[name] && filepath.Clean(filepath.Dir(path)) == filepath.Clean(root)
}

type rootFileInfo struct {
	Path string
	Role string
}

type pkgInfo struct {
	ImportPath string
	Doc        string
	Files      []string
	HasTests   bool
}

type contractInfo struct {
	Path       string
	ID         string
	Title      string
	Required   []string
	Properties []string
}

type migrationInfo struct {
	Path    string
	Summary string
}

type recipeInfo struct {
	Path       string
	ID         string
	SourceType string
}

type adapterInfo struct {
	Path           string `json:"-"`
	Name           string `json:"name"`
	Stage          string `json:"stage"`
	Runtime        string `json:"runtime"`
	GPURequired    bool   `json:"gpu_required"`
	TimeoutSec     int    `json:"timeout_sec"`
	IdleTimeoutSec int    `json:"idle_timeout_sec"`
	SupportsBatch  bool   `json:"supports_batch"`
}

func readModuleName(goModPath string) string {
	f, err := os.Open(goModPath)
	if err != nil {
		return "farms"
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if mod != "" {
				return mod
			}
		}
	}
	return "farms"
}

func scanRootFiles(root string) []rootFileInfo {
	known := []rootFileInfo{
		{Path: "CLAUDE.md", Role: "Єдина інструкція агентів: правила, гейт, карта задач, спека"},
		{Path: "AGENTS.md", Role: "Вказівник на CLAUDE.md для Codex і Antigravity"},
		{Path: "PROJECT_MAP.md", Role: "Жива карта файлів, пакетів і контрактів (`factory map`)"},
		{Path: "TASKS.md", Role: "Єдиний беклог: зроблено й залишилося"},
		{Path: ".env.example", Role: "Шаблон змінних середовища"},
		{Path: ".gitignore", Role: "Виключення секретів, кешів, бінарників і медіа"},
		{Path: "go.mod", Role: "Модуль Go та дозволені залежності"},
	}
	var out []rootFileInfo
	for _, item := range known {
		if _, err := os.Stat(filepath.Join(root, item.Path)); err == nil {
			out = append(out, item)
		}
	}
	return out
}

func scanGoPackages(root, moduleName string) ([]pkgInfo, error) {
	type dirAcc struct {
		doc      string
		files    []string
		hasTests bool
	}
	acc := make(map[string]*dirAcc)
	fset := token.NewFileSet()

	for _, base := range []string{"cmd", "internal"} {
		baseDir := filepath.Join(root, base)
		if _, err := os.Stat(baseDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(baseDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if skipDir(root, path, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			relDir, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			relDir = filepath.ToSlash(relDir)
			entry, ok := acc[relDir]
			if !ok {
				entry = &dirAcc{}
				acc[relDir] = entry
			}
			if strings.HasSuffix(d.Name(), "_test.go") {
				entry.hasTests = true
				return nil
			}
			entry.files = append(entry.files, d.Name())
			if entry.doc == "" {
				f, parseErr := parser.ParseFile(fset, path, nil, parser.PackageClauseOnly|parser.ParseComments)
				if parseErr == nil && f.Doc != nil {
					entry.doc = firstSentence(f.Doc.Text())
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	dirs := make([]string, 0, len(acc))
	for dir := range acc {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	pkgs := make([]pkgInfo, 0, len(dirs))
	for _, dir := range dirs {
		entry := acc[dir]
		if len(entry.files) == 0 {
			continue
		}
		sort.Strings(entry.files)
		doc := entry.doc
		if doc == "" {
			doc = "—"
		}
		pkgs = append(pkgs, pkgInfo{
			ImportPath: moduleName + "/" + dir,
			Doc:        doc,
			Files:      entry.files,
			HasTests:   entry.hasTests,
		})
	}
	return pkgs, nil
}

func firstSentence(raw string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if cleaned == "" {
		return ""
	}
	if idx := strings.Index(cleaned, ". "); idx >= 0 {
		return cleaned[:idx+1]
	}
	return cleaned
}

func scanContracts(root string) ([]contractInfo, error) {
	pattern := filepath.Join(root, "contracts", "*.schema.json")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)

	out := make([]contractInfo, 0, len(matches))
	for _, path := range matches {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var doc struct {
			ID         string         `json:"$id"`
			Title      string         `json:"title"`
			Required   []string       `json:"required"`
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		props := make([]string, 0, len(doc.Properties))
		for k := range doc.Properties {
			props = append(props, k)
		}
		sort.Strings(props)
		rel, _ := filepath.Rel(root, path)
		out = append(out, contractInfo{
			Path:       filepath.ToSlash(rel),
			ID:         doc.ID,
			Title:      doc.Title,
			Required:   doc.Required,
			Properties: props,
		})
	}
	return out, nil
}

func scanMigrations(root string) ([]migrationInfo, error) {
	matches, err := filepath.Glob(filepath.Join(root, "migrations", "*.sql"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)

	out := make([]migrationInfo, 0, len(matches))
	for _, path := range matches {
		rel, _ := filepath.Rel(root, path)
		summary := "SQL-міграція"
		if f, err := os.Open(path); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if strings.HasPrefix(line, "--") {
					if c := strings.TrimSpace(strings.TrimPrefix(line, "--")); c != "" {
						summary = c
						break
					}
				} else if line != "" {
					break
				}
			}
			_ = f.Close()
		}
		out = append(out, migrationInfo{
			Path:    filepath.ToSlash(rel),
			Summary: summary,
		})
	}
	return out, nil
}

func scanRecipes(root string) ([]recipeInfo, error) {
	matches, err := filepath.Glob(filepath.Join(root, "config", "recipes", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)

	out := make([]recipeInfo, 0, len(matches))
	for _, path := range matches {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var r struct {
			ID         string `json:"recipe_id"`
			SourceType string `json:"source_type"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if r.ID == "" {
			r.ID = strings.TrimSuffix(filepath.Base(path), ".json")
		}
		if r.SourceType == "" {
			r.SourceType = "—"
		}
		rel, _ := filepath.Rel(root, path)
		out = append(out, recipeInfo{
			Path:       filepath.ToSlash(rel),
			ID:         r.ID,
			SourceType: r.SourceType,
		})
	}
	return out, nil
}

func scanAdapters(root string) ([]adapterInfo, error) {
	adaptersDir := filepath.Join(root, "adapters")
	if _, err := os.Stat(adaptersDir); os.IsNotExist(err) {
		return nil, nil
	}

	var out []adapterInfo
	err := filepath.WalkDir(adaptersDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if skipDir(root, path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "adapter.json" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var m adapterInfo
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		m.Path = filepath.ToSlash(rel)
		out = append(out, m)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out, nil
}
