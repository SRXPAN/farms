package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/diskguard"
	"farms/internal/doctor"
)

// supportPackage writes a report a person can read before anybody else does. It holds facts about the program and
// this PC. Texts, names of brands and channels, files, profiles, the settings and the database never enter it.
func (s *Server) supportPackage(ctx context.Context, now time.Time) (string, error) {
	c, err := s.newScrubber(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	head := func(title string) { fmt.Fprintf(&b, "\n== %s ==\n", title) }
	line := func(parts ...string) {
		b.WriteString(strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · "))
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Frankenstein: пакет діагностики\nСтворено %s UTC\nБез ключів, текстів, назв брендів і каналів, профілів, адрес та шляхів до ваших файлів.\n", now.UTC().Format("2006-01-02 15:04"))

	head("Програма")
	build := Build()
	line("Версія "+s.opts.Version, build.Commit, map[bool]string{true: "встановлена копія", false: "робоча копія"}[s.setup != nil])
	if m, err := s.opts.Store.LatestMigration(ctx); err == nil {
		line("База даних " + m)
	}

	head("Комп’ютер")
	free, _ := diskguard.FreeBytes(s.opts.Root)
	for _, r := range s.pc.read(free).Judge() {
		line(r.Title+": "+c.clean(r.Value), map[string]string{"warn": "застереження", "bad": "замало"}[r.Level], c.clean(r.Note))
	}

	if s.setup != nil && s.setup.manager != nil {
		head("Компоненти")
		catalog := s.setup.manager.Catalog()
		for _, item := range s.setup.manager.Items() {
			part, _ := catalog.Find(item.ID)
			line(item.ID+" "+part.Version, string(item.Condition))
		}
		if job := s.setup.manager.Status(); job.Detail != "" {
			line("Остання помилка встановлення", job.ErrorID, c.clean(job.Detail))
		}
	}

	head("Перевірки")
	for _, check := range doctor.Run(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, s.opts.EnvPath) {
		name := check.Name
		if strings.HasPrefix(name, proxyModule) {
			name = "proxy"
		}
		line(string(check.Status), c.clean(name), c.clean(check.Detail))
	}

	head("Підключення")
	cfg, err := s.loadConfig()
	if err != nil {
		return "", err
	}
	line(connectionsInUse(cfg)...)

	head("Зараз")
	if run := s.run.snapshot(); run.Running {
		kind, _, _ := strings.Cut(run.Kind, " ")
		line("Виконується: "+c.clean(kind), "від "+run.StartedAt)
	} else {
		line("Нічого не виконується", c.clean(run.Error))
	}
	counts, err := s.opts.Store.StateCounts(ctx)
	if err != nil {
		return "", err
	}
	for _, n := range counts {
		line(fmt.Sprintf("%s %s: %d", n.Table, n.Status, n.Count))
	}

	head("Зупинені роботи")
	works, err := s.opts.Store.StoppedWork(ctx, 30)
	if err != nil {
		return "", err
	}
	for _, w := range works {
		line(w.At, w.Kind+" "+w.ID, w.Status, w.Code, "спроб "+strconv.Itoa(w.Retries), c.clean(w.Reason))
	}
	if len(works) == 0 {
		line("Немає")
	}

	head("Останні помилки журналу")
	log := s.logErrors(40)
	for _, l := range log {
		line(l.at, l.level, c.clean(l.text))
	}
	if len(log) == 0 {
		line("Немає")
	}
	text := b.String()
	if c.secrets.ContainsSecret(text) {
		return "", errors.New("у пакеті лишилися приватні дані, тому його не створено. Напишіть нам опис проблеми без пакета")
	}
	return text, nil
}

// connectionsInUse names the services, never the values of their fields.
func connectionsInUse(cfg config.Config) []string {
	var on []string
	for name := range connectable {
		if connected(cfg, name) {
			on = append(on, name)
		}
	}
	slices.Sort(on)
	if len(on) == 0 {
		return []string{"Нічого не підключено"}
	}
	return on
}

type logLine struct{ at, level, text string }

var (
	reLogLevel = regexp.MustCompile(`\blevel=(WARN|ERROR)\b`)
	reLogField = regexp.MustCompile(`(\w+)=("(?:[^"\\]|\\.)*"|\S*)`)
)

// logErrors takes only the message and its reason: other fields of the log can name a topic or a channel.
func (s *Server) logErrors(limit int) []logLine {
	f, err := os.Open(filepath.Join(s.opts.Root, "logs", "factory.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 2<<20 {
		_, _ = f.Seek(-2<<20, 2)
	}
	var out []logLine
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 4<<20)
	for scan.Scan() {
		if !reLogLevel.MatchString(scan.Text()) {
			continue
		}
		field := map[string]string{}
		for _, m := range reLogField.FindAllStringSubmatch(scan.Text(), -1) {
			v := m[2]
			if plain, err := strconv.Unquote(v); err == nil {
				v = plain
			}
			if _, seen := field[m[1]]; !seen {
				field[m[1]] = v
			}
		}
		text := field["msg"]
		if e := field["err"] + field["error"]; e != "" {
			text += ": " + e
		}
		out = append(out, logLine{field["time"], field["level"], text})
	}
	return out[max(0, len(out)-limit):]
}
