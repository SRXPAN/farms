package cloudart_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/artpack"
	"farms/internal/cloudart"
	"farms/internal/cloudart/testkit"
)

func TestTimeAndPriceOfTheConsent(t *testing.T) {
	f := start(t)
	f.agree("trial", 3, many(3)...)
	f.later(31 * time.Minute)
	f.run(f.engine(), 2)
	if f.fal.Taken() != 0 || f.count(cloudart.Canceled) != 3 || f.get().State != cloudart.Pick {
		t.Fatal(f.calls())
	}
	f.agree("trial", 1, many(1)...)
	f.fal.Set(func(s *testkit.Fal) { s.Price = 0.05 })
	f.run(f.engine(), 3)
	if o := f.get(); f.fal.Taken() != 0 || o.State != cloudart.Stopped || !strings.Contains(o.Note, "ціну") {
		t.Fatal(o, f.fal.Taken())
	}
	// The reserve is counted in money too: two calls are allowed, the money is enough for one.
	o := f.get()
	o.PriceDraw, o.PriceEdit = 50_000, 50_000
	calls := []cloudart.Call{cloudart.Plan(o, cloudart.Part{Name: "trial"}, 8), cloudart.Plan(o, cloudart.Part{Name: "trial"}, 9)}
	if err := f.store.CloudAgree(t.Context(), o, o.State, cloudart.Consent{Stage: "trial", Calls: 2, Micro: 60_000, Minutes: 30}, calls, f.clock()); err != nil {
		t.Fatal(err)
	}
	f.run(f.engine(), 5)
	if f.fal.Taken() != 1 {
		t.Fatal(f.fal.Taken(), f.calls())
	}
}

func TestTheSetIsDrawnFromTheChosenPicture(t *testing.T) {
	f := start(t)
	f.picked()
	f.fits["body_wave"] = cloudart.Fit{Why: "Змінилося обличчя"}
	f.agree("batch", 4, "eyes_closed", "mouth_D", "body_wave")
	f.fal.Set(func(s *testkit.Fal) { s.Fail = "wide open" }) // the mouth
	f.run(f.engine(), 6)
	f.fal.Set(func(s *testkit.Fal) { s.Fail = "" })
	f.run(f.engine(), 12)
	// Four calls were agreed: three parts and one second attempt. The other bad drawing waits for the owner.
	n, _ := cloudart.Used(f.calls())
	if o := f.get(); o.State != cloudart.Review || n != 5 || f.fal.Taken() != 5 || o.NeckY != 494 || f.fal.Uploads != 1 {
		t.Fatal(o.State, n, f.fal.Uploads, f.calls())
	}
	for i, p := range f.fal.Pictures {
		if want := min(i, 1); p != want { // the trial had no reference, every other drawing had the chosen one
			t.Fatal(f.fal.Pictures)
		}
	}
	h := f.fal.Headers[1]
	if h.Get("X-Fal-No-Retry") != "1" || h.Get("X-Fal-Request-Start-Timeout") != "600" || !strings.Contains(h.Get("X-Fal-Object-Lifecycle-Preference"), "86400") {
		t.Fatal(h)
	}
	if err := f.store.CloudPick(t.Context(), f.order.ID, f.calls()[0].ID, f.clock()); err == nil {
		t.Fatal("another character under a half drawn set")
	}
	bad := cloudart.Latest(f.calls())
	drop := ""
	for _, c := range bad {
		if c.Fit == "ok" {
			drop = c.ID
		}
	}
	if err := f.store.CloudDrop(t.Context(), f.order.ID, drop, true, f.clock()); err != nil {
		t.Fatal(err)
	}
	f.run(f.engine(), 2)
	if f.get().State != cloudart.Review || cloudart.Ready(f.calls()) == "" || f.fal.Taken() != 5 {
		t.Fatal(f.get().State, f.calls())
	}
}

func TestStrangeAnswersAreNotKept(t *testing.T) {
	f := start(t)
	for i, change := range []func(*testkit.Fal){
		func(s *testkit.Fal) { s.Strange = "https://fal.media.example.org/a.png" },
		func(s *testkit.Fal) { s.Strange = "http://127.0.0.1/secret" },
		func(s *testkit.Fal) { s.Strange = "https://user@v3b.fal.media/files/a.png" },
		func(s *testkit.Fal) { s.Strange, s.Draw = "", func(string, int64) []byte { return []byte("<html>") } },
	} {
		f.fal.Set(change)
		f.agree("trial", 1, many(1)...)
		f.run(f.engine(), 5)
		if f.count(cloudart.Failed) != i+1 {
			t.Fatal(i, f.calls())
		}
	}
	files, _ := filepath.Glob(filepath.Join(cloudart.Dir(f.root, f.order.ID), "*"))
	if len(files) != 0 || !strings.Contains(f.get().Note, "Жодного") {
		t.Fatal(files, f.get().Note)
	}
}

func TestReferenceLeavesOnlyThePicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3000, 2000))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{90, 60, 200, 255}), image.Point{}, draw.Src)
	var photo bytes.Buffer
	_ = jpeg.Encode(&photo, img, nil)
	secret := []byte("GPS 50.45 30.52 owner")
	raw := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(secret) + 2)}, secret...)
	raw = append(raw, photo.Bytes()[2:]...)
	clean, err := cloudart.Clean(raw)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := png.DecodeConfig(bytes.NewReader(clean))
	if bytes.Contains(clean, []byte("GPS")) || cfg.Width*cfg.Height > 1_000_000 || cfg.Width != 1024 && cfg.Width < 900 {
		t.Fatal(cfg)
	}
	if again, _ := cloudart.Clean(raw); !bytes.Equal(again, clean) {
		t.Fatal("the same picture gives different copies")
	}
	for _, bad := range [][]byte{nil, []byte("PK\x03\x04"), testkit.Plain("", 1)[:900]} {
		if _, err := cloudart.Clean(bad); err == nil {
			t.Fatal("taken")
		}
	}
	for _, bad := range []string{"", "x", "see https://a.b", "me@example.org", `C:\Users\me`, strings.Repeat("a", 501)} {
		if _, err := cloudart.Describe(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestQuoteCountsTheWorstCase(t *testing.T) {
	o := cloudart.Order{PriceDraw: 5_000, PriceEdit: 10_000}
	if q := o.Trials(4); q.Likely != 20_000 || q.Most != 20_000 || q.Calls != 4 {
		t.Fatal(q)
	}
	if q := o.Set(9); q.Calls != 12 || q.Spare != 3 || q.Likely != 90_000 || q.Most != 240_000 {
		t.Fatal(q)
	}
	o.Refs = []string{"a", "b"}
	if q := o.Trials(1); q.Likely != 10_000 || q.Most != 30_000 {
		t.Fatal(q)
	}
	for look, want := range map[string]string{"зелений дракон": "magenta", "violet cat": "green"} {
		o.Look = look
		if ask := o.Ask(cloudart.Part{Name: "trial"}); !strings.Contains(ask, "bright "+want) {
			t.Fatal(ask)
		}
	}
}

// The layers of Bolt stand for the local check. The pack has to pass the same door as a pack from a file.
func TestAssembledPackPassesTheLibrary(t *testing.T) {
	f := start(t)
	f.picked()
	f.agree("batch", 3, "eyes_closed", "mouth_D", "body_wave")
	f.run(f.engine(), 10)
	layers := cloudart.LayerDir(f.root, f.order.ID)
	if err := os.MkdirAll(layers, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"head", "body_idle", "eyes_open", "mouth_X", "eyes_closed", "mouth_D", "body_wave"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "config", "mascots", "bolt", n+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(layers, n+".png"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for revision := 1; revision <= 2; revision++ {
		n, err := f.store.NextEdition(t.Context(), f.order.Brand, f.order.Character)
		if err != nil || n != revision {
			t.Fatal(n, err)
		}
		p, files, err := cloudart.Assemble(f.root, f.get(), f.calls(), n, f.clock())
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		w, _ := z.Create("pack.json")
		_ = json.NewEncoder(w).Encode(p)
		for name, raw := range files {
			w, _ = z.Create(name)
			_, _ = w.Write(raw)
		}
		z.Close()
		if _, _, err = artpack.Read(out.Bytes()); err != nil {
			t.Fatal(err)
		}
		if p.Origin.Method != "generated" || len(p.Origin.References) != 4 || p.Origin.Seed == nil || *p.Origin.Seed == 0 {
			t.Fatal(p.Origin)
		}
		if err = p.Save(f.root, files); err != nil {
			t.Fatal(err)
		}
		if err = f.store.ImportArt(t.Context(), f.order.Brand, p, p.Coverage(files)); err != nil {
			t.Fatal(err)
		}
		if revision == 1 {
			if err = f.store.CloudFinish(t.Context(), f.order.ID, p.Key(), f.clock()); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, err := f.store.ArtLibrary(t.Context(), f.order.Brand)
	if err != nil || len(a) != 2 || a[0].Status != "pending" || a[0].Allowed() == nil {
		t.Fatal(a, err)
	}
	if err = os.Remove(filepath.Join(layers, "eyes_closed.png")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = cloudart.Assemble(f.root, f.get(), f.calls(), 3, f.clock()); err == nil {
		t.Fatal("a pack without a layer")
	}
}

func TestTheKeyStaysWithTheProvider(t *testing.T) {
	f := start(t)
	f.picked() // the simulator refuses a file host that receives a key and any other host without it
	seen := map[string]bool{}
	cloud := cloudart.NewFal(func() (string, func(string) string) {
		return "", func(real string) string { u, _ := url.Parse(real); seen[u.Host] = true; return f.fal.Address(real) }
	})
	if _, _, err := cloud.Prices(t.Context()); err == nil || len(seen) != 1 {
		t.Fatal(err, seen)
	}
	for _, address := range []string{"https://queue.fal.run.example.org/x", "http://queue.fal.run/x", "https://queue.fal.run:8443/x", "https://a@queue.fal.run/x"} {
		if _, _, err := cloud.Status(t.Context(), address); err != cloudart.ErrGone {
			t.Fatal(address, err)
		}
	}
	if len(seen) != 1 {
		t.Fatal(seen)
	}
}
