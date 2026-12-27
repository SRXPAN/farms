package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/rights"
)

// helperFinal compares a finished film with its plan like the real renderer. The next line of PIPE_FINAL is one
// answer, so a repair can be followed step by step: "ok", "down", or looks to add.
func helperFinal(req models.AdapterRequest) {
	raw, _ := json.Marshal(req.Payload)
	_ = os.WriteFile(filepath.Join(req.Workdir, "final.json"), raw, 0o644)
	var p struct {
		Cuts  []fileCut `json:"cuts"`
		Lines []struct {
			Scene int   `json:"scene"`
			Start int64 `json:"start_ms"`
		} `json:"lines"`
	}
	_ = json.Unmarshal(raw, &p)
	out := fileReport{Frames: 4 * len(p.Cuts), Jumps: []int64{}}
	for _, c := range p.Cuts {
		what := "shot"
		if c.Show != "shot" && c.Show != "corner" && c.Show != "" {
			what = "scene"
		}
		out.Looks = append(out.Looks, fileLook{Scene: c.Scene, At: c.First * 1000 / 30, What: what, State: "ok"})
	}
	for i, l := range p.Lines {
		out.Lines = append(out.Lines, fileLine{Line: i + 1, Scene: l.Scene, At: l.Start, State: "ok"})
	}
	if path := os.Getenv("PIPE_FINAL"); path != "" {
		plan, _ := os.ReadFile(path)
		step, rest, _ := strings.Cut(string(plan), "\n")
		_ = os.WriteFile(path, []byte(rest), 0o644)
		switch step {
		case "", "ok":
		case "down":
			writeResult(nil)
			return
		default:
			var more fileReport
			if err := json.Unmarshal([]byte(step), &more); err != nil {
				panic(err)
			}
			out.Looks, out.Lines = append(out.Looks, more.Looks...), append(out.Lines, more.Lines...)
		}
	}
	data := map[string]any{}
	raw, _ = json.Marshal(out)
	_ = json.Unmarshal(raw, &data)
	writeResult(data)
}

// helperSubs writes the captions a real montage would make from the words of the voice.
func helperSubs(req models.AdapterRequest) {
	text := "one two"
	path, _ := req.Payload["words_path"].(string)
	if raw, err := os.ReadFile(path); err == nil {
		var words []struct {
			Word string `json:"word"`
		}
		_ = json.Unmarshal(raw, &words)
		var list []string
		for _, w := range words {
			list = append(list, w.Word)
		}
		text = strings.Join(list, " ")
	}
	if os.Getenv("PIPE_LOST_WORDS") != "" {
		text = text[:len(text)/2]
	}
	_ = os.WriteFile(filepath.Join(req.Workdir, "subs.ass"), []byte("Dialogue: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,"+text+"\n"), 0o644)
}

// finals plans the answers of the next checks of finished files.
func finals(t *testing.T, steps ...string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "finals")
	if err := os.WriteFile(path, []byte(strings.Join(steps, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIPE_FINAL", path)
}

func badLook(scene int, what string) string {
	return fmt.Sprintf(`{"looks":[{"scene":%d,"at_ms":2000,"what":%q,"state":"bad","value":5}]}`, scene, what)
}

// permit lets a brand use everything it has in its library.
func permit(t *testing.T, s *db.Store) {
	t.Helper()
	rows, err := s.Reader().Query("SELECT id FROM topic_shots")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	seen := map[string]bool{}
	for _, id := range ids {
		sh, err := s.GetTopicShot(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if key := sh.RightsKey(); !seen[key] {
			seen[key] = true
			if err := s.SetFootageGrant(t.Context(), id, &rights.Grant{Kind: rights.Own}, regressNow); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// laterThan moves the clock past every pause between two attempts.
func laterThan(now func() time.Time) func() time.Time {
	return func() time.Time { return now().Add(30 * time.Minute) }
}

// renderBreaks counts the montages of a video. PIPE_RENDER_LIMIT is how many of them work.
func renderBreaks(req models.AdapterRequest) bool {
	path := filepath.Join(req.Workdir, "render.calls")
	done, _ := os.ReadFile(path)
	_ = os.WriteFile(path, append(done, '.'), 0o644)
	limit := os.Getenv("PIPE_RENDER_LIMIT")
	return limit != "" && fmt.Sprint(len(done)) >= limit
}
