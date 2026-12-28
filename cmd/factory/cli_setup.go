package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/components"
	"farms/internal/diskguard"
	"farms/internal/toolchain"
)

// runSetup does the work of «Налаштування → Встановлення» without the window: for support and for the test of a clean PC.
func runSetup(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "тека ферми")
	program := fs.String("package", "", "тека встановленої програми з файлами версії")
	install := fs.String("install", "", "встановити: base, all або назви через кому")
	repair := fs.String("repair", "", "полагодити один компонент")
	verify := fs.Bool("verify", false, "порівняти кожен байт установленого з переліком")
	accept := fs.Bool("accept-licenses", false, "підтвердити умови компонентів, показані без --install")
	asJSON := fs.Bool("json", false, "вивести стан у JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	abs, err := filepath.Abs(*root)
	if err != nil {
		return fail(err)
	}
	if *program != "" {
		if err := components.Sync(*program, abs, true); err != nil {
			return fail(err)
		}
	}
	if !components.Managed(abs) && (*install != "" || *repair != "") {
		return fail(errors.New("це робоча копія, її програми встановлює розробник. Вкажіть --root установленої ферми"))
	}
	m, err := components.Open(abs)
	if err != nil {
		return fail(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *install != "" || *repair != "" {
		ids := chosen(m.Catalog(), *install)
		if *repair != "" {
			ids = []string{*repair}
		}
		if !*accept {
			printTerms(stdout, m, ids)
			return fail(errors.New("підтвердьте умови ключем --accept-licenses"))
		}
		if err := follow(ctx, m, ids, *repair != "", stdout); err != nil {
			return fail(err)
		}
	}
	if *verify {
		m.Refresh(true)
	}
	free, _ := diskguard.FreeBytes(abs)
	pc := toolchain.ReadPC(free)
	_ = toolchain.Resolve(abs).ActivateProcess()
	trials := toolchain.TryEncoders(ctx, pc.GPUs, filepath.Join(abs, "temp", "setup"), toolchain.ProbeDeps{})
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(map[string]any{"complete": m.Complete(), "items": m.Items(), "pc": pc.Judge(), "encoders": trials})
	} else {
		printSetup(stdout, m, pc, trials)
	}
	if !m.Complete() {
		return 1
	}
	return 0
}

func chosen(c components.Catalog, names string) []string {
	var ids []string
	for _, name := range strings.Split(names, ",") {
		if name = strings.TrimSpace(name); name != "base" && name != "all" {
			if name != "" {
				ids = append(ids, name)
			}
			continue
		}
		for _, x := range c.Components {
			if x.Required || name == "all" {
				ids = append(ids, x.ID)
			}
		}
	}
	return ids
}

func printTerms(w io.Writer, m *components.Manager, ids []string) {
	for _, x := range m.Catalog().Components {
		if slices.Contains(ids, x.ID) {
			fmt.Fprintf(w, "%s %s · %.0f МБ · %s · %s\n", x.Title, x.Version, float64(x.DownloadBytes())/1e6, x.License, x.LicenseURL)
			if x.Notice != "" {
				fmt.Fprintf(w, "  %s\n", x.Notice)
			}
		}
	}
}

func follow(ctx context.Context, m *components.Manager, ids []string, repair bool, w io.Writer) error {
	if err := m.Start(ids, repair); err != nil {
		return err
	}
	defer context.AfterFunc(ctx, m.Cancel)()
	last := ""
	for {
		job := m.Status()
		line := ""
		for _, id := range job.Order {
			if phase := job.Phases[id]; phase != components.PhaseWait && phase != components.PhaseReady {
				line = id + " " + phase
			}
		}
		if line != last && line != "" {
			fmt.Fprintf(w, "%s · %.0f з %.0f МБ\n", line, float64(job.Done)/1e6, float64(job.Total)/1e6)
			last = line
		}
		if !job.Running {
			m.Wait()
			if job.Canceled {
				return errors.New("зупинено, завантажене збережено")
			}
			if job.Error != "" {
				return fmt.Errorf("%s: %s", job.ErrorID, job.Error)
			}
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func printSetup(w io.Writer, m *components.Manager, pc toolchain.PC, trials []toolchain.EncoderTrial) {
	for _, r := range pc.Judge() {
		fmt.Fprintf(w, "[%s] %s: %s %s\n", r.Level, r.Title, r.Value, r.Note)
	}
	for _, t := range trials {
		if t.OK {
			fmt.Fprintf(w, "[ok] %s: %d мс\n", t.Encoder, t.MS)
		} else {
			fmt.Fprintf(w, "[--] %s: %s\n", t.Encoder, t.Reason)
		}
	}
	for _, item := range m.Items() {
		x, _ := m.Catalog().Find(item.ID)
		fmt.Fprintf(w, "[%s] %s %s %s\n", item.Condition, x.Title, x.Version, item.Detail)
	}
}
