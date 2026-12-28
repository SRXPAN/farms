package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/components"
	"farms/internal/db"
	"farms/migrations"
)

// The test program itself plays the core of both versions: it migrates, answers, serves pages and stops like factory.exe.
// config/behaviour.txt of a version says how it fails.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "ui" {
		if err := playCore(os.Args[2:]); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "cut" { // the power goes off right after a phase was written down
		s := &Switch{Root: os.Args[2], Patience: 20 * time.Second}
		s.Say = func(phase string) {
			if phase == os.Args[3] {
				os.Exit(7)
			}
		}
		fmt.Println(s.Run(context.Background()))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const (
	oldSchema = "0044" // the installed version knows migrations below it
	nextSQL   = "9001_next.sql"
)

func schema(version string) fs.FS {
	out := fstest.MapFS{}
	names, _ := migrations.FS.ReadDir(".")
	for _, f := range names {
		if version != "0.2.0" || f.Name() < oldSchema {
			raw, _ := migrations.FS.ReadFile(f.Name())
			out[f.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	return out
}

func playCore(args []string) error {
	fl := flag.NewFlagSet("ui", flag.ContinueOnError)
	root, program, addr := fl.String("root", "", ""), fl.String("package", "", ""), fl.String("addr", "", "")
	fl.Bool("no-browser", false, "")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if err := components.Sync(*program, *root, false); err != nil {
		return err
	}
	pack, err := components.InstalledPack(*root)
	if err != nil {
		return err
	}
	raw, _ := os.ReadFile(filepath.Join(*program, "config", "behaviour.txt"))
	how := strings.TrimSpace(string(raw))
	if rest, ok := strings.CutPrefix(how, "live-"); ok { // fails only on the real farm, the copy has not shown it
		if how = rest; strings.Contains(filepath.ToSlash(*root), "/updates/rehearsal") {
			how = ""
		}
	}
	switch how {
	case "nostart":
		return errors.New("бракує бібліотеки")
	case "silent":
		time.Sleep(time.Minute)
	}
	store, err := db.Open(filepath.Join(*root, "data", "factory.db"))
	if err != nil {
		return err
	}
	defer store.Close()
	files := schema(pack.Version).(fstest.MapFS)
	if how == "badmigration" {
		files[nextSQL] = &fstest.MapFile{Data: []byte("ALTER TABLE brands ADD COLUMN next TEXT; ALTER TABLE nowhere ADD COLUMN x TEXT;")}
	}
	if err := store.MigrateFS(context.Background(), files); err != nil {
		return err
	}
	if how == "loses" {
		if _, err := store.Writer().Exec(`UPDATE publications SET status='CANCELLED'`); err != nil {
			return err
		}
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	token, stop := os.Getenv("FACTORY_SHUTDOWN_TOKEN"), make(chan struct{})
	fmt.Printf("Visual Workbench: http://%s/\n", ln.Addr())
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/system/shutdown" && r.Header.Get("X-Factory-Token") == token:
				close(stop)
			case r.URL.Path == "/api/health":
				_ = json.NewEncoder(w).Encode(health{OK: true, Root: *root, Release: pack.Version})
			case how == "nopages" && r.URL.Path == "/api/publications":
				w.WriteHeader(http.StatusInternalServerError)
			default:
				fmt.Fprint(w, "[]")
			}
		}))
	}()
	<-stop
	time.Sleep(50 * time.Millisecond)
	return nil
}

// ---------- an installed copy with a farm ----------

type bench struct {
	t             *testing.T
	root, program string
	key           ed25519.PrivateKey
}

func put(t *testing.T, name string, raw []byte) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, raw, 0o644)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// lay writes a whole program: the two executables, the signed list of components and files only this version has.
func lay(t *testing.T, dir, version, behaviour string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	core := read(t, exe)
	put(t, filepath.Join(dir, CoreExe), core)
	put(t, filepath.Join(dir, ShellExe), []byte("window "+version))
	for _, name := range []string{components.CatalogPath, components.SignaturePath} {
		put(t, filepath.Join(dir, name), read(t, filepath.Join("..", "..", filepath.FromSlash(name))))
	}
	put(t, filepath.Join(dir, "config", "behaviour.txt"), []byte(behaviour))
	put(t, filepath.Join(dir, "config", "shared.txt"), []byte("shared "+version))
	put(t, filepath.Join(dir, "config", "only-"+version+".txt"), []byte(version))
	pack, err := components.ListPack(dir, version)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pack)
	put(t, filepath.Join(dir, components.PackName), raw)
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	b := &bench{t: t, root: filepath.Join(dir, "Програма-data"), program: filepath.Join(dir, "Програма")}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b.key = private
	openKey = func() string { return base64.StdEncoding.EncodeToString(public) }
	t.Cleanup(func() { openKey = components.PublicKey })
	lay(t, b.program, "0.2.0", "")
	if err := components.Sync(b.program, b.root, false); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(b.root, ".env"), []byte("KEY=1"))
	store := b.open()
	defer store.Close()
	if err := store.MigrateFS(t.Context(), schema("0.2.0")); err != nil {
		t.Fatal(err)
	}
	now := db.FormatTime(time.Now())
	if _, err := store.CreateBrand(t.Context(), db.Brand{ID: "br_a", Slug: "a", Name: "A", Niche: "x", Language: "uk-UA", MarketCountry: "UA", Status: "ACTIVE"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,profile_dir,account_status,created_at,updated_at) VALUES('acc_a','br_a','youtube','@a','manual_outbox','p','ACTIVE','%s','%s')`,
	} {
		if _, err := store.Writer().Exec(strings.ReplaceAll(q, "%s", now)); err != nil {
			t.Fatal(err)
		}
	}
	topic, err := store.CreateTopic(t.Context(), "br_a", "Черга", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	video, err := store.CreateTopicVideo(t.Context(), topic, "Hook", `{"schema_version":1}`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES('pub_a',?,'acc_a','youtube','SCHEDULED',?,?,?)`, video.ID, now, now, now); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *bench) database() string { return filepath.Join(b.root, "data", "factory.db") }

func (b *bench) open() *db.Store {
	b.t.Helper()
	store, err := db.Open(b.database())
	if err != nil {
		b.t.Fatal(err)
	}
	return store
}

func (b *bench) manager(store *db.Store) *Manager {
	m := NewManager(b.root, b.program, store)
	m.Shell, m.Patience = "", 15*time.Second
	m.Pause = func(int) time.Duration { return time.Millisecond }
	return m
}

// kit builds the published files of a version.
func (b *bench) kit(version, behaviour string) (release, sig, archive []byte) {
	b.t.Helper()
	dir := b.t.TempDir()
	lay(b.t, dir, version, behaviour)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var unpacked int64
	err := filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, full)
		w, err := z.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Store})
		if err != nil {
			return err
		}
		raw := read(b.t, full)
		unpacked += int64(len(raw))
		_, err = w.Write(raw)
		return err
	})
	if err = errors.Join(err, z.Close()); err != nil {
		b.t.Fatal(err)
	}
	r, err := Describe(dir, version, "0.2.0", "2026-12-28", "9999_last.sql", []string{"Зміна"})
	if err != nil {
		b.t.Fatal(err)
	}
	put(b.t, filepath.Join(dir, "kit"), buf.Bytes())
	sum, err := components.Hash(filepath.Join(dir, "kit"))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Kit = Kit{Name: "Frankenstein-" + version + ".zip", Size: int64(buf.Len()), SHA256: sum, Unpacked: unpacked}
	release, _ = json.Marshal(r)
	return release, b.sign(release), buf.Bytes()
}

func (b *bench) sign(raw []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(b.key, raw)))
}

// single is the update file for a computer without a network.
func single(t *testing.T, release, sig, kit []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range []struct {
		name string
		raw  []byte
	}{{ReleaseName, release}, {SignatureName, sig}, {KitName, kit}} {
		w, err := z.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Store})
		if err == nil {
			_, err = w.Write(e.raw)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// state is everything a failed update may not change: the program, the version files, the keys and the rows.
func (b *bench) state() map[string]string {
	b.t.Helper()
	out := map[string]string{}
	for _, dir := range []string{b.program, filepath.Join(b.root, "config"), filepath.Join(b.root, ".env")} {
		_ = filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out[full], err = components.Hash(full)
			}
			return err
		})
	}
	farm, err := ReadFarm(b.t.Context(), b.database())
	if err != nil {
		b.t.Fatal(err)
	}
	out["schema"] = farm.Migration
	for table, rows := range farm.Rows {
		out[table] = fmt.Sprint(rows)
	}
	return out
}

func (b *bench) same(want map[string]string) {
	b.t.Helper()
	got := b.state()
	for name := range want {
		if got[name] != want[name] {
			b.t.Errorf("%s: %q, was %q", name, got[name], want[name])
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			b.t.Errorf("left behind: %s", name)
		}
	}
}

// ready prepares a version from a file and lets the farm go, the way the window stops its core.
func (b *bench) ready(version, behaviour string) {
	b.t.Helper()
	store := b.open()
	defer store.Close()
	m := b.manager(store)
	r, sig, kit := b.kit(version, behaviour)
	if err := m.Import(bytes.NewReader(single(b.t, r, sig, kit))); err != nil {
		b.t.Fatal(err)
	}
	if err := m.Prepare(version); err != nil {
		b.t.Fatal(err)
	}
	m.Wait()
	if st, _ := m.Status(); st.Error != "" {
		b.t.Fatal(st.Error)
	}
	if j, ok := m.Prepared(); !ok || j.To != version {
		b.t.Fatalf("not prepared: %+v", j)
	}
}

func (b *bench) switcher() *Switch {
	return &Switch{Root: b.root, Patience: 5 * time.Second, Say: func(string) {}}
}

func TestReasonIsReadable(t *testing.T) {
	for line, want := range map[string]string{
		`time=2026-12-28T22:55:36+01:00 level=ERROR msg="помилка відкриття БД" err="міграція 0050: \"UNIQUE\" failed"`: `помилка відкриття БД: міграція 0050: "UNIQUE" failed`,
		`time=2026-12-28T22:55:36+01:00 level=ERROR msg=зупинка`:                                                       "зупинка",
		`бракує бібліотеки msg="x"`:                                                                                    `бракує бібліотеки msg="x"`,
		`time=зламано`: "time=зламано",
	} {
		if got := plainLine(line); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
