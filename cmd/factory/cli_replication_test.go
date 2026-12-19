package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func TestReplicationCommand(t *testing.T) {
	root := t.TempDir()
	store, _, err := openMigratedStore(context.Background(), root, filepath.Join(root, "data", "factory.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, slug := range []string{"one", "two"} {
		b, err := store.CreateBrand(context.Background(), db.Brand{Slug: slug, Name: slug, Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
	}
	_ = store.Close()
	run := func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := replicationCLI(args, &out, &stderr); code != want {
			t.Fatalf("%v: code %d, want %d: %s", args, code, want, stderr.String())
		}
		return strings.TrimSpace(out.String())
	}
	id := run(0, "set", "--root", root, "--from", ids[0], "--to", ids[1], "--min24", "900")
	if list := run(0, "list", "--root", root); !strings.Contains(list, id) || !strings.Contains(list, "900") || !strings.Contains(list, "true") {
		t.Fatalf("list: %s", list)
	}
	if off := run(0, "set", "--root", root, "--from", ids[0], "--to", ids[1], "--off"); off != id {
		t.Fatalf("the pair keeps its rule: %s != %s", off, id)
	}
	run(1, "set", "--root", root, "--from", ids[0], "--to", ids[0])
	run(0, "delete", "--root", root, id)
	run(1, "delete", "--root", root, id)
	run(2, "rename")
}
