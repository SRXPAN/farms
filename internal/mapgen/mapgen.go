// Package mapgen scans the repository and deterministically generates the
// auto-managed section of PROJECT_MAP.md between AUTO markers.
package mapgen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// BeginMarker marks the start of the auto-generated section in PROJECT_MAP.md.
	BeginMarker = "<!-- AUTO:BEGIN -->"
	// EndMarker marks the end of the auto-generated section in PROJECT_MAP.md.
	EndMarker = "<!-- AUTO:END -->"
)

// Generate scans root and returns deterministic Markdown for the auto-managed section.
func Generate(root string) (string, error) {
	moduleName := readModuleName(filepath.Join(root, "go.mod"))
	rootFiles := scanRootFiles(root)
	pkgs, err := scanGoPackages(root, moduleName)
	if err != nil {
		return "", fmt.Errorf("сканування Go-пакетів: %w", err)
	}
	contracts, err := scanContracts(root)
	if err != nil {
		return "", fmt.Errorf("сканування контрактів: %w", err)
	}
	migrations, err := scanMigrations(root)
	if err != nil {
		return "", fmt.Errorf("сканування міграцій: %w", err)
	}
	recipes, err := scanRecipes(root)
	if err != nil {
		return "", fmt.Errorf("сканування рецептів: %w", err)
	}
	adapters, err := scanAdapters(root)
	if err != nil {
		return "", fmt.Errorf("сканування адаптерів: %w", err)
	}

	var b strings.Builder
	writeRootSection(&b, rootFiles)
	writePackagesSection(&b, pkgs)
	writeContractsSection(&b, contracts)
	writeMigrationsSection(&b, migrations)
	writeRecipesSection(&b, recipes)
	writeAdaptersSection(&b, adapters)
	return strings.TrimRight(b.String(), "\n"), nil
}

// Sync compares generated Markdown against the AUTO section of mapPath and
// updates the file atomically when checkOnly is false and changes exist.
func Sync(mapPath, generated string, checkOnly bool) (bool, error) {
	raw, err := os.ReadFile(mapPath)
	if err != nil {
		return false, fmt.Errorf("читання %s: %w", mapPath, err)
	}

	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	beginLine, endLine := -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == BeginMarker && beginLine == -1 {
			beginLine = i
		} else if trimmed == EndMarker && beginLine >= 0 && endLine == -1 {
			endLine = i
			break
		}
	}
	if beginLine < 0 || endLine < 0 || endLine <= beginLine {
		return false, errors.New("у файлі відсутні або пошкоджені маркери <!-- AUTO:BEGIN --> / <!-- AUTO:END --> на окремих рядках")
	}

	prefix := strings.Join(lines[:beginLine+1], "\n")
	suffix := strings.Join(lines[endLine:], "\n")
	updated := prefix + "\n" + strings.TrimSpace(generated) + "\n" + suffix

	if updated == text {
		return false, nil
	}
	if checkOnly {
		return true, nil
	}

	if err := writeAtomic(mapPath, []byte(updated)); err != nil {
		return false, err
	}
	return true, nil
}

func writeAtomic(target string, data []byte) error {
	part := target + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("створення тимчасового файлу %s: %w", part, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return fmt.Errorf("запис %s: %w", part, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return fmt.Errorf("синхронізація %s: %w", part, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return fmt.Errorf("закриття %s: %w", part, err)
	}
	if err := os.Rename(part, target); err != nil {
		_ = os.Remove(part)
		return fmt.Errorf("перейменування %s -> %s: %w", part, target, err)
	}
	return nil
}

func writeRootSection(b *strings.Builder, items []rootFileInfo) {
	b.WriteString("## Кореневі файли\n\n")
	b.WriteString("| Шлях | Роль |\n|---|---|\n")
	for _, it := range items {
		fmt.Fprintf(b, "| `%s` | %s |\n", it.Path, it.Role)
	}
	b.WriteString("\n")
}

func writePackagesSection(b *strings.Builder, pkgs []pkgInfo) {
	b.WriteString("## Go-пакети (`cmd/`, `internal/`)\n\n")
	if len(pkgs) == 0 {
		b.WriteString("_Go-пакетів не знайдено._\n\n")
		return
	}
	b.WriteString("| Пакет | Опис | Файли | Тести |\n|---|---|---|---|\n")
	for _, p := range pkgs {
		testMark := "ні"
		if p.HasTests {
			testMark = "так"
		}
		fmt.Fprintf(b, "| `%s` | %s | `%s` | %s |\n", p.ImportPath, escapePipes(p.Doc), strings.Join(p.Files, "`, `"), testMark)
	}
	b.WriteString("\n")
}

func writeContractsSection(b *strings.Builder, items []contractInfo) {
	b.WriteString("## Контракти (`contracts/*.schema.json`)\n\n")
	if len(items) == 0 {
		b.WriteString("_JSON-схем не знайдено._\n\n")
		return
	}
	b.WriteString("| Файл | Title (`$id`) | Обов'язкові поля | Властивості |\n|---|---|---|---|\n")
	for _, c := range items {
		fmt.Fprintf(b, "| `%s` | %s (`%s`) | `%s` | `%s` |\n",
			c.Path, c.Title, c.ID, strings.Join(c.Required, "`, `"), strings.Join(c.Properties, "`, `"))
	}
	b.WriteString("\n")
}

func writeMigrationsSection(b *strings.Builder, items []migrationInfo) {
	b.WriteString("## Міграції БД (`migrations/*.sql`)\n\n")
	if len(items) == 0 {
		b.WriteString("_Міграції ще не створені (очікуються з Фази 1 згідно з YAGNI)._\n\n")
		return
	}
	b.WriteString("| Файл | Опис |\n|---|---|\n")
	for _, m := range items {
		fmt.Fprintf(b, "| `%s` | %s |\n", m.Path, escapePipes(m.Summary))
	}
	b.WriteString("\n")
}

func writeRecipesSection(b *strings.Builder, items []recipeInfo) {
	b.WriteString("## Рецепти обробки (`config/recipes/*.json`)\n\n")
	if len(items) == 0 {
		b.WriteString("_Рецепти ще не створені (очікуються з Фази 2 згідно з YAGNI)._\n\n")
		return
	}
	b.WriteString("| Файл | ID рецепта | Тип донора |\n|---|---|---|\n")
	for _, r := range items {
		fmt.Fprintf(b, "| `%s` | `%s` | `%s` |\n", r.Path, r.ID, r.SourceType)
	}
	b.WriteString("\n")
}

func writeAdaptersSection(b *strings.Builder, items []adapterInfo) {
	b.WriteString("## Адаптери (`adapters/**/adapter.json`)\n\n")
	if len(items) == 0 {
		b.WriteString("_Адаптери ще не зареєстровані (очікуються з Фази 2 згідно з YAGNI)._\n\n")
		return
	}
	b.WriteString("| Назва | Етап | Runtime | GPU | Timeout / Idle (с) | Batch | Шлях |\n|---|---|---|---|---|---|---|\n")
	for _, a := range items {
		fmt.Fprintf(b, "| `%s` | `%s` | `%s` | %t | %d / %d | %t | `%s` |\n",
			a.Name, a.Stage, a.Runtime, a.GPURequired, a.TimeoutSec, a.IdleTimeoutSec, a.SupportsBatch, a.Path)
	}
	b.WriteString("\n")
}

func escapePipes(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}
