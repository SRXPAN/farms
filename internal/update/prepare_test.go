package update

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/components"
)

func TestOnlyAGoodFileIsTaken(t *testing.T) {
	b := newBench(t)
	was := b.state()
	store := b.open()
	defer store.Close()
	r, sig, kit := b.kit("0.3.0", "")
	broken := bytes.Clone(kit)
	broken[len(broken)/2] ^= 1
	text := func(old, now string) []byte { return bytes.Replace(r, []byte(old), []byte(now), 1) }
	older, far, newer := text(`"version":"0.3.0"`, `"version":"0.2.0"`), text(`"from":"0.2.0"`, `"from":"0.2.9"`), text("9999_last.sql", "0001_init.sql")
	older = bytes.Replace(older, []byte(`"from":"0.2.0"`), []byte(`"from":"0.1.0"`), 1)
	for name, c := range map[string]struct {
		file []byte
		want string
	}{
		"other key":       {single(t, r, bytes.Repeat([]byte("A"), 88), kit), "підпис"},
		"changed text":    {single(t, text("Зміна", "Інша"), sig, kit), "підпис"},
		"changed kit":     {single(t, r, sig, broken), "пошкоджено"},
		"cut kit":         {single(t, r, sig, kit[:len(kit)/2]), "пошкоджено"},
		"longer kit":      {single(t, r, sig, append(bytes.Clone(kit), 0)), "пошкоджено"},
		"cut file":        {single(t, r, sig, kit)[:len(kit)/2], "пошкоджено"},
		"not a zip":       {[]byte("hello"), "пошкоджено"},
		"same version":    {single(t, older, b.sign(older), kit), "остання версія"},
		"too far":         {single(t, far, b.sign(far), kit), "проміжну"},
		"newer database":  {single(t, newer, b.sign(newer), kit), "новіша"},
		"another version": {single(t, text(`"version":"0.3.0"`, `"version":"0.4.0"`), b.sign(text(`"version":"0.3.0"`, `"version":"0.4.0"`)), kit), "замість"},
	} {
		m := b.manager(store)
		err := m.Import(bytes.NewReader(c.file))
		if err == nil { // the kit itself is looked at when it is unpacked
			err = m.Prepare("0.4.0")
			m.Wait()
			if st, _ := m.Status(); err == nil && st.Error != "" {
				err = errors.New(st.Error)
			}
			m.forget()
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if _, ok := m.Prepared(); ok {
			t.Errorf("%s: prepared", name)
		}
	}
	b.same(was)
}

func TestAFullDiskIsNamedBeforeTheDownload(t *testing.T) {
	b := newBench(t)
	store := b.open()
	defer store.Close()
	m := b.manager(store)
	m.Free = func(string) (uint64, error) { return components.Spare + 1000, nil }
	r, sig, kit := b.kit("0.3.0", "")
	if err := m.Import(bytes.NewReader(single(t, r, sig, kit))); !errors.Is(err, components.ErrNoSpace) {
		t.Fatal(err)
	}
	m.Free = func(string) (uint64, error) { return 1 << 40, nil }
	if err := m.Import(bytes.NewReader(single(t, r, sig, kit))); err != nil {
		t.Fatal(err)
	}
	m.Free = func(string) (uint64, error) { return 0, nil }
	if err := m.Prepare("0.3.0"); !errors.Is(err, components.ErrNoSpace) {
		t.Fatal(err)
	}
	// The next start offers the file while it is there: without an address there is nowhere else to take it.
	if _, offer := b.manager(store).Status(); offer == nil {
		t.Fatal("файл забуто після перезапуску")
	}
	if err := os.RemoveAll(at(b.root, "downloads")); err != nil {
		t.Fatal(err)
	}
	if _, offer := b.manager(store).Status(); offer != nil {
		t.Fatal("пропонується файл, якого вже немає")
	}
}

// A version that does not work on the copy never comes near the farm.
func TestARehearsalStopsABadVersion(t *testing.T) {
	for how, want := range map[string]string{"nostart": "бракує бібліотеки", "badmigration": "nowhere", "nopages": "не відкриває", "loses": "публікації"} {
		t.Run(how, func(t *testing.T) {
			b := newBench(t)
			was := b.state()
			store := b.open()
			defer store.Close()
			m := b.manager(store)
			r, sig, kit := b.kit("0.3.0", how)
			if err := errors.Join(m.Import(bytes.NewReader(single(t, r, sig, kit))), m.Prepare("0.3.0")); err != nil {
				t.Fatal(err)
			}
			m.Wait()
			if st, _ := m.Status(); !strings.Contains(st.Error, want) || !strings.Contains(st.Error, "нічого не змінено") {
				t.Fatal(st.Error)
			}
			if _, ok := m.Prepared(); ok {
				t.Fatal("prepared")
			}
			if _, err := os.Stat(at(b.root, "rehearsal")); !os.IsNotExist(err) {
				t.Error("the copy stays", err)
			}
			b.same(was)
		})
	}
}

func TestABrokenLineGoesOnFromTheSameByte(t *testing.T) {
	b := newBench(t)
	r, sig, kit := b.kit("0.3.0", "")
	var sent, cuts atomic.Int64
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch name := strings.TrimPrefix(req.URL.Path, "/"); name {
		case ReleaseName:
			_, _ = w.Write(r)
		case SignatureName:
			_, _ = w.Write(sig)
		default:
			if down.Load() {
				panic(http.ErrAbortHandler)
			}
			if cuts.Add(1) == 1 { // the line breaks in the middle
				w.Header().Set("Content-Length", "99999999")
				n, _ := w.Write(kit[:len(kit)/3])
				sent.Add(int64(n))
				w.(http.Flusher).Flush()
				down.Store(true)
				panic(http.ErrAbortHandler)
			}
			if req.Header.Get("Range") == "" {
				t.Error("started over")
			}
			http.ServeContent(w, req, name, time.Time{}, bytes.NewReader(kit))
		}
	}))
	defer srv.Close()
	raw, _ := json.Marshal(map[string]string{"feed": srv.URL})
	put(t, filepath.Join(b.root, filepath.FromSlash(FeedPath)), raw)
	store := b.open()
	defer store.Close()
	m := b.manager(store)
	if err := m.Check(); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	st, offer := m.Status()
	if offer == nil || offer.Version != "0.3.0" || st.Checked.IsZero() {
		t.Fatal(st, offer)
	}
	if err := m.Prepare("0.3.0"); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if st, _ = m.Status(); !strings.Contains(st.Error, "Завантажене збережено") {
		t.Fatal(st.Error)
	}
	m = b.manager(store) // the program was closed in between
	if _, offer = m.Status(); offer == nil {
		t.Fatal("the offer is forgotten")
	}
	if c, err := m.Price(*offer); err != nil || c.Download >= offer.Kit.Size || c.Download == 0 {
		t.Fatal(c, err)
	}
	down.Store(false)
	if err := m.Prepare("0.3.0"); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if st, _ = m.Status(); st.Error != "" {
		t.Fatal(st.Error)
	}
	if _, ok := m.Prepared(); !ok {
		t.Fatal("not prepared")
	}
	m.Drop()
	if _, ok := m.Prepared(); ok {
		t.Fatal("a person has given it up")
	}
}

func TestAnUnreachableAddressKeepsTheOffer(t *testing.T) {
	b := newBench(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	raw, _ := json.Marshal(map[string]string{"feed": srv.URL})
	put(t, filepath.Join(b.root, filepath.FromSlash(FeedPath)), raw)
	store := b.open()
	defer store.Close()
	for range 2 {
		m := b.manager(store)
		if err := m.Check(); err != nil {
			t.Fatal(err)
		}
		m.Wait()
		if st, _ := m.Status(); !strings.Contains(st.Error, "адресою оновлень") {
			t.Fatal(st)
		}
		srv.Close() // then there is no server at all
	}
	for _, bad := range []string{"http://example.com/", "https://user:pass@example.com/", "https://example.com/?key=1", "file:///c:/x"} {
		raw, _ := json.Marshal(map[string]string{"feed": bad})
		put(t, filepath.Join(b.root, filepath.FromSlash(FeedPath)), raw)
		if b.manager(store).Online() {
			t.Error(bad)
		}
	}
}

// Setup replaces the program without a switch, so the first start of the new core protects the farm by itself.
func TestTheFirstStartAfterSetupMigratesACopyFirst(t *testing.T) {
	b := newBench(t)
	was := b.state()
	store := b.open()
	defer store.Close()
	bad := schema("0.3.0").(fstest.MapFS)
	bad[nextSQL] = &fstest.MapFile{Data: []byte("UPDATE publications SET status='CANCELLED';")}
	if err := Migrate(t.Context(), store, b.root, bad); err == nil || !strings.Contains(err.Error(), "публікації") {
		t.Fatal(err)
	}
	b.same(was)
	if err := Migrate(t.Context(), store, b.root, schema("0.3.0")); err != nil {
		t.Fatal(err)
	}
	copies, _ := filepath.Glob(filepath.Join(b.root, "backups", "factory_*.db"))
	if len(copies) != 2 {
		t.Fatal(copies)
	}
	if err := Migrate(t.Context(), store, b.root, schema("0.3.0")); err != nil {
		t.Fatal(err)
	}
	if again, _ := filepath.Glob(filepath.Join(b.root, "backups", "factory_*.db")); len(again) != 2 {
		t.Error("a start without news needs no copy")
	}
}

func TestVersionsAreOrderedAsNumbers(t *testing.T) {
	for _, c := range [][2]string{{"0.2.0", "0.10.0"}, {"0.9.9", "1.0.0"}, {"0.3.0", "0.3.1"}} {
		if Compare(c[0], c[1]) >= 0 || Compare(c[1], c[0]) <= 0 {
			t.Error(c)
		}
	}
}
