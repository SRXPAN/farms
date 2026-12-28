package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/toolchain"
)

func TestAnInstalledAdapterStartsWithItsOwnPython(t *testing.T) {
	root := t.TempDir()
	layout := toolchain.Resolve(root)
	dir := filepath.Join(root, "adapters", "mutator", "tts")
	env := filepath.Join(dir, ".venv")
	if err := os.MkdirAll(env, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	entry := []string{"uv", "run", "--frozen", "main.py", "--serve"}
	_, err := entryFor(layout, dir, entry)
	if missing := IsMissingPart(err); missing == nil || !strings.Contains(missing.Error(), "«Озвучення»") || !strings.Contains(missing.Error(), "Встановлення") {
		t.Fatal("без uv і середовища людина має побачити назву компонента", err)
	}
	if err := os.WriteFile(filepath.Join(env, EnvMarker), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := entryFor(layout, dir, entry)
	if err != nil || strings.Join(got, " ") != filepath.Join(env, "Scripts", "python.exe")+" main.py --serve" {
		t.Fatal(got, err)
	}
	if got, err = entryFor(layout, dir, []string{"python", "main.py"}); err != nil || got[0] != "python" {
		t.Fatal("інший запуск лишається без змін", got, err)
	}
}

func TestACheckoutKeepsUv(t *testing.T) {
	root := t.TempDir()
	uv := filepath.Join(root, "tools", "uv", "uv.exe")
	if err := os.MkdirAll(filepath.Dir(uv), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uv, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := entryFor(toolchain.Resolve(root), filepath.Join(root, "adapters", "mutator", "tts"), []string{"uv", "run", "main.py"})
	if err != nil || strings.Join(got, " ") != "uv run main.py" {
		t.Fatal(got, err)
	}
}

func TestAMissingAdapterIsNamedForAPerson(t *testing.T) {
	_, err := LoadManifest(filepath.Join(t.TempDir(), "ingestion", "footage_scout", "adapter.json"))
	if missing := IsMissingPart(err); missing == nil || missing.Error() != "Не встановлено компонент «Перевірка кадрів». Відкрийте «Налаштування» → «Встановлення»" {
		t.Fatal(err)
	}
	_, err = LoadManifest(filepath.Join(t.TempDir(), "ingestion", "semantic_embed", "adapter.json"))
	if missing := IsMissingPart(err); missing == nil || !strings.Contains(missing.Error(), "«Пошук схожих тем» не входить") || strings.Contains(missing.Error(), "Встановлення") {
		t.Fatal("людину послано на сторінку, де цього компонента немає", err)
	}
}
