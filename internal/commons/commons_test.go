package commons

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fake func(*http.Request) (int, string)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func client(f fake) *Client { c := New(); c.HTTP.Transport, c.Pause = f, 0; return c }

func row(title, license, extra, address string, seconds string) string {
	return `{"title":"` + title + `","index":1,"imageinfo":[{"size":4,"duration":` + seconds + `,"url":"` + address + `",
	"extmetadata":{"License":{"value":"` + license + `"}` + extra + `}}]}`
}

func TestSearchKeepsOnlyFreeTracksOfTheRightLength(t *testing.T) {
	up := "https://upload.wikimedia.org/x/a.ogg"
	var asked string
	c := client(func(r *http.Request) (int, string) {
		asked = r.URL.Query().Get("gsrsearch")
		if strings.Contains(r.UserAgent(), "@") || r.Header.Get("Cookie") != "" {
			t.Error("personal data in the request")
		}
		return 200, `{"query":{"pages":[` + strings.Join([]string{
			row("File:Good.ogg", "cc0", "", up, "90"),
			row("File:By.ogg", "cc-by-4.0", "", up, "90"),
			row("File:Pd.ogg", "pd-old", "", up, "90"),
			row("File:Short.ogg", "cc0", "", up, "3"),
			row("File:Mark.ogg", "cc0", `,"Restrictions":{"value":"trademarked"}`, up, "90"),
			row("File:Elsewhere.ogg", "cc0", "", "https://evil.example/a.ogg", "90"),
			row("File:Midi.mid", "cc0", "", "https://upload.wikimedia.org/x/a.mid", "90"),
		}, ",") + `]}}`
	})
	got, err := c.Search(context.Background(), "music", `techno" intitle:secret`)
	if err != nil || len(got) != 1 || got[0].Name != "Good" {
		t.Fatal(got, err)
	}
	if strings.Contains(asked, "intitle:secret") {
		t.Fatal("search operators must be removed", asked)
	}
	if got, _ := c.Search(context.Background(), "sfx", "hit"); len(got) != 1 || got[0].Name != "Short" {
		t.Fatal(got)
	}
	if _, err := c.Search(context.Background(), "sfx", `"`); err == nil {
		t.Fatal("empty query sent")
	}
}

func TestBusyArchiveIsNotAnEmptyResult(t *testing.T) {
	for _, f := range []fake{
		func(*http.Request) (int, string) { return 429, "" },
		func(*http.Request) (int, string) { return 200, `{"error":{"code":"cirrussearch-too-busy-error"}}` },
	} {
		if _, err := client(f).Search(context.Background(), "music", "techno"); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
}

func TestDownloadIsWholeOrAbsent(t *testing.T) {
	c := client(func(*http.Request) (int, string) { return 200, "data" })
	target := filepath.Join(t.TempDir(), "a", "x.ogg")
	tr := Track{url: "https://upload.wikimedia.org/x/a.ogg", Bytes: 9}
	if err := c.Download(context.Background(), tr, target); err == nil {
		t.Fatal("a short file was accepted")
	}
	if left, _ := os.ReadDir(filepath.Dir(target)); len(left) != 0 {
		t.Fatal("leftovers", left)
	}
	tr.Bytes = 4
	if err := c.Download(context.Background(), tr, target); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "data" {
		t.Fatal(string(raw))
	}
}
