package server

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"farms/internal/config"
)

// settingsFacts is what the repository says about its parameters. docs/specs/settings.md has to say the same.
type settingsFacts struct {
	template  map[string]string            // .env.example
	loaded    []string                     // config.KnownKeys: Doctor calls every other name a typo
	fields    map[string]bool              // key -> secret, the fields of the forms
	forms     map[string][]string          // module -> keys, the forms a person sees
	api       map[string][]string          // module -> keys, everything the save request accepts
	read      map[string]string            // key -> file that reads it from the environment
	contains  func(file, word string) bool // the file exists and names the word
	hidden    func(key string) bool        // the value is kept out of logs and answers
	emptyFail func(key string) bool        // an erased value makes the configuration invalid
}

type settingRow struct {
	key, owner, kind, where, check, applies, empty, file, symbol string
	service                                                      bool
}

var (
	settingName  = regexp.MustCompile("`([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*_[A-Z0-9*]+)`")
	settingWords = map[string][]string{
		"owner":   {"ПК", "бренд", "акаунт", "бренд*", "акаунт*"},
		"kind":    {"секрет", "приватне", "відкрите"},
		"applies": {"робота", "одразу", "запуск"},
	}
)

func parseSettings(text string) []settingRow {
	var rows []settingRow
	for line := range strings.SplitSeq(text, "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		names := settingName.FindAllStringSubmatch(cells[0], -1)
		if !strings.HasPrefix(line, "| `") || len(names) == 0 {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		for _, name := range names {
			row := settingRow{key: name[1], service: len(cells) != 10}
			if !row.service {
				row.owner, row.kind, row.where, row.check, row.applies, row.empty = cells[1], cells[2], cells[5], cells[6], cells[7], cells[8]
			}
			reader := strings.SplitN(strings.TrimPrefix(cells[len(cells)-1], "`"), "`", 2)
			row.file, row.symbol = reader[0], row.key
			if len(reader) == 2 && strings.TrimSpace(reader[1]) != "" {
				row.symbol = strings.TrimSpace(reader[1])
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func modulesOf(where, prefix string) []string {
	rest, ok := strings.CutPrefix(where, prefix)
	if !ok {
		return nil
	}
	return strings.Split(strings.ReplaceAll(rest, " ", ""), ",")
}

// settingsDrift lists every difference between the specification and the repository.
func settingsDrift(rows []settingRow, f settingsFacts) []string {
	var out []string
	say := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	known := map[string]settingRow{}
	for _, r := range rows {
		if _, twice := known[r.key]; twice {
			say("%s: описано двічі", r.key)
		}
		known[r.key] = r
	}
	row := func(key string) (settingRow, bool) {
		if r, ok := known[key]; ok {
			return r, true
		}
		for name, r := range known {
			if prefix, family := strings.CutSuffix(name, "*"); family && strings.HasPrefix(key, prefix) {
				return r, true
			}
		}
		return settingRow{}, false
	}
	for _, key := range slices.Sorted(maps.Keys(f.template)) {
		if r, ok := row(key); !ok || r.service {
			say("%s: є в .env.example, але не класифіковано", key)
		}
		if !slices.Contains(f.loaded, key) && !config.IsProxyKey(key) {
			say("%s: Doctor назве це ім’я одруком", key)
		}
	}
	for _, key := range f.loaded {
		if _, ok := row(key); !ok {
			say("%s: завантажується, але не класифіковано", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.read)) {
		if _, ok := row(key); !ok {
			say("%s: читає %s, але не класифіковано", key, f.read[key])
		}
	}
	accepted := map[string][]string{}
	for module, keys := range f.api {
		for _, key := range keys {
			accepted[key] = append(accepted[key], module)
			if _, ok := f.fields[key]; !ok {
				say("%s: модуль %s просить поле без опису", key, module)
			}
		}
	}
	for module, keys := range f.forms {
		if !slices.Equal(keys, f.api[module]) {
			say("%s: форма і запит збереження мають різні поля", module)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.fields)) {
		if r, ok := row(key); !ok || r.service {
			say("%s: зайве поле форми, параметр не класифіковано", key)
		}
		if len(accepted[key]) == 0 {
			say("%s: поле не належить жодному модулю", key)
		}
	}
	for _, r := range rows {
		if r.file == "" || !f.contains(r.file, strings.TrimSuffix(r.symbol, "*")) {
			say("%s: немає споживача, %q не містить %s", r.key, r.file, r.symbol)
		}
		if r.service {
			if _, ok := f.template[r.key]; ok {
				say("%s: службова змінна потрапила в .env.example", r.key)
			}
			continue
		}
		for name, got := range map[string]string{"owner": r.owner, "kind": r.kind, "applies": r.applies} {
			if !slices.Contains(settingWords[name], got) {
				say("%s: невідоме значення %q", r.key, got)
			}
		}
		if _, ok := f.template[r.key]; !ok && !strings.HasSuffix(r.key, "*") {
			say("%s: описано, але немає в .env.example", r.key)
		}
		if r.check == "" || r.empty == "" {
			say("%s: немає перевірки або опису порожнього значення", r.key)
		}
		seen := slices.Concat(modulesOf(r.where, "форма: "), modulesOf(r.where, "API: "))
		if len(seen) == 0 && r.where != "файл" {
			say("%s: незрозуміло, де змінити: %q", r.key, r.where)
		}
		if secret, ok := f.fields[r.key]; ok != (len(seen) > 0) {
			say("%s: опис каже %q, форма знає поле: %t", r.key, r.where, ok)
		} else if ok && secret != (r.kind == "секрет") {
			say("%s: вид %q, а форма вважає секретом: %t", r.key, r.kind, secret)
		}
		for _, module := range seen {
			_, visible := f.forms[module]
			if !slices.Contains(accepted[r.key], module) || visible != strings.HasPrefix(r.where, "форма") {
				say("%s: модуль %s не відповідає формам", r.key, module)
			}
		}
		if key := strings.Replace(r.key, "*", "TEST", 1); f.hidden(key) != (r.kind == "секрет") {
			say("%s: вид %q, а приховування каже інше", r.key, r.kind)
		}
		if _, ok := f.template[r.key]; ok && f.emptyFail(r.key) != strings.HasPrefix(r.empty, "помилка") {
			say("%s: порожнє значення поводиться не так, як описано (%s)", r.key, r.empty)
		}
	}
	slices.Sort(out)
	return out
}

const (
	repo    = "../.."
	proxies = "PROXY_*" // the owner names them, each one is a connection of its own
)

func readRepo(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

var (
	envName      = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)
	envReader    = regexp.MustCompile(`LookupSecret|LookupEnv|Getenv|Setenv|\.Extras\[`)
	pythonReader = regexp.MustCompile(`os\.(?:environ\.get\(|environ\[|getenv\()["']([A-Z][A-Z0-9_]+)["']`)
	scriptReader = regexp.MustCompile(`\$env:((?:FACTORY|RESTIC|LLM|TELEGRAM|TRACKER)_[A-Z0-9_]+)`)
	shellReader  = regexp.MustCompile(`"(FRANKENSTEIN_[A-Z_]+|FACTORY_[A-Z_]+)"`)
	// Words of the same shape in the files that read parameters. They are states and variables of Windows itself.
	notSettings = []string{"ACTION_REQUIRED", "IN_PROGRESS", "WARMING_UP", "LC_ALL", "LC_CTYPE",
		"NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PROCESSOR_IDENTIFIER"}
)

func goStrings(t *testing.T, src string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// readers finds every parameter that the code takes from the environment. Tests and installed packages do not count.
func readers(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{"cmd", "internal", "adapters", "scripts", "desktop/src-tauri/src"} {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"tests", "node_modules", "__pycache__"}, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(repo, p)
			rel = filepath.ToSlash(rel)
			pattern := map[string]*regexp.Regexp{".py": pythonReader, ".ps1": scriptReader, ".rs": shellReader}[filepath.Ext(p)]
			switch {
			case pattern != nil:
				for _, m := range pattern.FindAllStringSubmatch(readRepo(t, rel), -1) {
					out[m[1]] = rel
				}
			case strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go"):
				src := readRepo(t, rel)
				if !envReader.MatchString(src) {
					return nil
				}
				for _, s := range goStrings(t, src) {
					if envName.MatchString(s) && !slices.Contains(notSettings, s) {
						out[s] = rel
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func remember(ask func(string) bool) func(string) bool {
	seen := map[string]bool{}
	return func(key string) bool {
		if _, ok := seen[key]; !ok {
			seen[key] = ask(key)
		}
		return seen[key]
	}
}

func collectSettings(t *testing.T) settingsFacts {
	t.Helper()
	sample := readRepo(t, ".env.example")
	template := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^(?:# ?)?([A-Z][A-Z0-9_]+)=(.*)$`).FindAllStringSubmatch(sample, -1) {
		template[m[1]] = m[2]
	}
	f := settingsFacts{template: template, loaded: config.KnownKeys(), fields: map[string]bool{proxies: true},
		forms: maps.Clone(configurableIntegrationKeys), api: maps.Clone(integrationKeys), read: readers(t)}
	f.forms["проксі"], f.api["проксі"] = []string{proxies}, []string{proxies}
	for key, meta := range integrationFieldSpecs {
		f.fields[key] = meta.Secret
	}
	// The environment of the person who runs the test must not decide anything.
	for _, key := range slices.Concat(slices.Collect(maps.Keys(template)), f.loaded) {
		if old, ok := os.LookupEnv(key); ok {
			t.Setenv(key, old) // restores it after the test
			_ = os.Unsetenv(key)
		}
	}
	path := filepath.Join(t.TempDir(), "sample.env")
	load := func(text string) config.Config {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	keyed := strings.Replace(sample, "\nLLM_API_KEY=\n", "\nLLM_API_KEY=test-key\n", 1)
	if errs := load(keyed).Validate(); len(errs) > 0 {
		t.Fatalf(".env.example з ключем моделі невалідний: %v", errs)
	}
	f.emptyFail = remember(func(key string) bool {
		return len(load(keyed+"\n"+key+"=\n").Validate()) > 0
	})
	f.hidden = remember(func(key string) bool {
		return slices.Contains(load(sample+"\n"+key+"=marker-value\n").SecretValues(), "marker-value")
	})
	f.contains = func(file, word string) bool {
		data, err := os.ReadFile(filepath.Join(repo, file))
		return err == nil && !strings.HasPrefix(file, "internal/config/") && !strings.HasSuffix(file, "_test.go") && strings.Contains(string(data), word)
	}
	return f
}

func TestSettingsSpec(t *testing.T) {
	facts := collectSettings(t)
	text := readRepo(t, "docs/specs/settings.md")
	if drift := settingsDrift(parseSettings(text), facts); len(drift) > 0 {
		t.Fatalf("docs/specs/settings.md розходиться з кодом:\n%s", strings.Join(drift, "\n"))
	}
	// Each case breaks one thing, and the test has to name it.
	with := func(change func(*settingsFacts)) settingsFacts {
		c := facts
		c.template, c.fields, c.api, c.read = maps.Clone(c.template), maps.Clone(c.fields), maps.Clone(c.api), maps.Clone(c.read)
		change(&c)
		return c
	}
	pexels := "| `PEXELS_API_KEY` | ПК | секрет |"
	for name, tt := range map[string]struct {
		text  string
		facts settingsFacts
		want  string
	}{
		"new key in the sample":   {text, with(func(f *settingsFacts) { f.template["NEW_LIMIT"] = "" }), "NEW_LIMIT: є в .env.example"},
		"new key in the code":     {text, with(func(f *settingsFacts) { f.read["NEW_LIMIT"] = "internal/x.go" }), "NEW_LIMIT: читає internal/x.go"},
		"new typed key":           {text, with(func(f *settingsFacts) { f.loaded = append(slices.Clone(f.loaded), "NEW_LIMIT") }), "NEW_LIMIT: завантажується"},
		"key unknown to Doctor":   {text, with(func(f *settingsFacts) { f.loaded = slices.Clone(f.loaded)[1:] }), config.KnownKeys()[0] + ": Doctor назве"},
		"extra field":             {text, with(func(f *settingsFacts) { f.fields["NEW_LIMIT"] = false }), "NEW_LIMIT: зайве поле форми"},
		"module without a field":  {text, with(func(f *settingsFacts) { f.api["llm"] = []string{"LLM_API_KEY", "NEW_LIMIT"} }), "NEW_LIMIT: модуль llm"},
		"no consumer":             {strings.ReplaceAll(text, "`internal/pipeline/topic_scout.go`", "`internal/config/config.go`"), facts, "PEXELS_API_KEY: немає споживача"},
		"secret called open":      {strings.Replace(text, pexels, "| `PEXELS_API_KEY` | ПК | відкрите |", 1), facts, "PEXELS_API_KEY: вид"},
		"unknown owner":           {strings.Replace(text, pexels, "| `PEXELS_API_KEY` | хтось | секрет |", 1), facts, "PEXELS_API_KEY: невідоме значення"},
		"described twice":         {text + "\n" + strings.Split(text[strings.Index(text, pexels):], "\n")[0], facts, "PEXELS_API_KEY: описано двічі"},
		"described without a key": {strings.Replace(text, pexels, "| `PEXELS_OLD_KEY` | ПК | секрет |", 1), facts, "PEXELS_OLD_KEY: описано, але немає"},
		"wrong empty value":       {strings.Replace(text, "| помилка | `cmd/factory/cli_ui.go`", "| 127.0.0.1:8080 | `cmd/factory/cli_ui.go`", 1), facts, "HTTP_ADDR: порожнє значення"},
	} {
		if drift := strings.Join(settingsDrift(parseSettings(tt.text), tt.facts), "\n"); !strings.Contains(drift, tt.want) {
			t.Errorf("%s: очікувалося %q, отримано:\n%s", name, tt.want, drift)
		}
	}
}
