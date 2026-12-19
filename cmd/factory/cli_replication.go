package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"farms/internal/db"
)

const replicationUsage = "factory replication list | set --from BRAND --to BRAND [--min24 N] [--min48 N] [--off] | delete RULE_ID"

// replicationCLI manages the rules that let the autopilot clone hits into another brand.
func replicationCLI(args []string, out, stderr io.Writer) int {
	if len(args) == 0 || !slices.Contains([]string{"list", "set", "delete"}, args[0]) {
		fmt.Fprintln(stderr, replicationUsage)
		return 2
	}
	fs := flag.NewFlagSet("replication "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія проєкту")
	dbPath := fs.String("db", "data/factory.db", "шлях до SQLite бази")
	from := fs.String("from", "", "бренд, чиї хіти клонувати")
	to := fs.String("to", "", "бренд, який отримує клони")
	min24 := fs.Int64("min24", 5000, "поріг переглядів за 24 години")
	min48 := fs.Int64("min48", 10000, "поріг переглядів від 48 годин")
	off := fs.Bool("off", false, "зберегти правило вимкненим")
	if fs.Parse(args[1:]) != nil {
		return 2
	}
	if want := map[string]int{"delete": 1}[args[0]]; fs.NArg() != want {
		fmt.Fprintln(stderr, replicationUsage)
		return 2
	}
	ctx := context.Background()
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	switch args[0] {
	case "list":
		rules, err := store.ListReplicationRules(ctx)
		if err != nil {
			return fail(err)
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tЗ\tДО\t24 ГОД\t48 ГОД\tУВІМКНЕНО")
		for _, r := range rules {
			fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%t\n", r.ID, r.SourceBrandID, r.TargetBrandID, r.MinViews24h, r.MinViews48h, r.Enabled)
		}
		_ = w.Flush()
	case "set":
		rule, err := store.SaveReplicationRule(ctx, db.ReplicationRule{SourceBrandID: *from, TargetBrandID: *to,
			MinViews24h: *min24, MinViews48h: *min48, Enabled: !*off}, time.Now())
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, rule.ID)
	case "delete":
		err := store.DeleteReplicationRule(ctx, fs.Arg(0))
		if errors.Is(err, sql.ErrNoRows) {
			return fail(errors.New("правило не знайдено"))
		}
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "видалено", fs.Arg(0))
	}
	return 0
}
