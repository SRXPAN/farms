package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/events"
)

// Everything planted here belongs to the person. None of it may reach a report for support, wherever it was written.
func TestSupportPackageHoldsNothingPrivate(t *testing.T) {
	s, call := newcomer(t)
	ctx := context.Background()
	call("PUT", "", map[string]any{"pc_seen": true}, 200)
	call("POST", "/brand", map[string]any{"name": "Таємна пекарня", "language": "uk-UA"}, 200)
	call("PUT", "", map[string]any{"title": "Рецепт бабусі Ганни", "text": "Нікому не кажіть про корицю"}, 200)
	env, _ := os.ReadFile(s.opts.EnvPath)
	const key, bot, proxy = "AIzaSyPLANTEDplanted0123456789abcdef", "123456789:AAPlantedBotTokenPlanted0123456789", "proxyuser77:proxypass77"
	env = append(env, []byte("\nLLM_API_KEY="+key+"\nTELEGRAM_BOT_TOKEN="+bot+"\nPROXY_TEST=socks5://"+proxy+"@proxy.example.org:1080\n")...)
	if err := os.WriteFile(s.opts.EnvPath, env, 0o600); err != nil {
		t.Fatal(err)
	}
	// Strings no setting and no table knows: only their shape gives them away.
	foreign := "ghp_unknownToken0123456789abcdefABCDEF"
	reason := strings.Join([]string{"запит https://api.example.com/v1?token=" + foreign, "ключ " + key, "бот " + bot, "проксі socks5://" + proxy + "@proxy.example.org:1080",
		`файл C:\Users\Іван Петренко\Videos\Весілля сестри.mp4: доступ заборонено`, `\\server\share\Договір.docx`, s.opts.Root + `\data\media\Моя пісня.mp3: пошкоджено`,
		"тема «Рецепт бабусі Ганни» і \"приватна цитата\"", "Таємна пекарня", "ТАЄМНА ПЕКАРНЯ", "лист ivan.petrenko@example.com", "@ivan_petrenko", "203.0.113.77:3128", "+380 67 123 45 67", foreign,
		s.opts.Root + `\temp\var_ab12\video.mp4 не знайдено`}, "; ")
	if err := s.opts.Store.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO sources(id,url,origin_platform,external_id,title,source_type,status,error_code,error_reason,created_at,updated_at)
 VALUES('src_ab12','https://private.example.com/watch','youtube','x9','Приватний ролик','longform','FAILED','INVALID_MEDIA',?,'2026-12-28T10:00:00Z','2026-12-28T10:00:00Z')`, reason)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	log, closer, err := events.NewLogger(filepath.Join(s.opts.Root, "logs", "factory.log"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("звичайний рядок про Приватний ролик")
	log.Warn("збій роботи", "topic", "невідома приватна тема", "err", reason)
	_ = closer.Close()

	h := s.Handler()
	rec := do(t, h, "POST", "/api/support/package", map[string]any{}, nil)
	var got struct{ Name, Text, SHA256 string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	me, _ := os.Hostname()
	for _, private := range []string{key, bot, "proxyuser77", "proxypass77", "example", foreign, "Іван", "Петренко", "Весілля", "Договір", "пісня", "Рецепт", "корицю", "цитата", "пекарн", "ПЕКАРН",
		"ivan", "petrenko", "203.0.113", "123 45 67", "Приватний", "приватна", "невідома", s.opts.Root, me, os.Getenv("USERPROFILE")} {
		if private != "" && strings.Contains(got.Text, private) {
			t.Errorf("the report holds %q", private)
		}
	}
	for _, useful := range []string{"src_ab12", "INVALID_MEDIA", "доступ заборонено", "== Комп’ютер ==", "джерела FAILED: 1", "збій роботи", `[папка програми]\temp\var_ab12\video.mp4 не знайдено`} {
		if !strings.Contains(got.Text, useful) {
			t.Errorf("the report has lost %q", useful)
		}
	}
	if t.Failed() || testing.Verbose() {
		t.Log(got.Text)
	}

	// Reading writes nothing; only the report that was read can be saved.
	folder := supportFolder()
	if _, err := os.Stat(folder); err == nil {
		t.Fatal("a look has already written a file")
	}
	if rec := do(t, h, "POST", "/api/support/package/save", map[string]string{"sha256": "other"}, nil); rec.Code != 409 {
		t.Fatal(rec.Code)
	}
	if rec := do(t, h, "POST", "/api/support/package/show", map[string]any{}, nil); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
	if rec := do(t, h, "POST", "/api/support/package/save", map[string]string{"sha256": got.SHA256}, nil); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	if saved, err := os.ReadFile(filepath.Join(folder, got.Name)); err != nil || string(saved) != got.Text {
		t.Fatal("the saved file differs from the one that was read", err)
	}
	shown := ""
	s.desk.show = func(file string) { shown = file }
	if rec := do(t, h, "POST", "/api/support/package/show", map[string]any{}, nil); rec.Code != 200 || shown == "" {
		t.Fatal(rec.Code, shown)
	}
}

func TestCostHistoryIsPerVideoAndDay(t *testing.T) {
	s, store, _ := newTestServer(t)
	ctx := context.Background()
	if err := store.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO llm_usage(at,model,local,input_tokens,output_tokens,cost_micro,success,job,variant_id) VALUES
 ('2026-12-27T10:00:00Z','m',0,100,50,2000,1,'a','var_1'),('2026-12-27T11:00:00Z','m',0,10,5,NULL,0,'a','var_1'),
 ('2026-12-28T10:00:00Z','m',0,7,3,40,1,'b',NULL),('2026-12-28T11:00:00Z','m',1,7,3,0,1,'a','var_1')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	view := decode[struct {
		Costs []struct {
			Day       string `json:"day"`
			Variant   string `json:"variant_id"`
			Calls     int    `json:"calls"`
			Failed    int    `json:"failed"`
			CostMicro int64  `json:"cost_micro"`
			Unpriced  int    `json:"unpriced"`
		} `json:"costs"`
	}](t, do(t, s.Handler(), "GET", "/api/support", nil, nil).Body.String())
	if c := view.Costs; len(c) != 3 || c[0].Day != "2026-12-28" || c[2].Variant != "var_1" || c[2].Calls != 2 || c[2].Failed != 1 || c[2].CostMicro != 2000 || c[2].Unpriced != 1 {
		t.Fatalf("%+v", view.Costs)
	}
}
