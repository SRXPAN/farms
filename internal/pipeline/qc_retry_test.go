package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/qc"
)

func TestRepairableQCOnly(t *testing.T) {
	for _, name := range []string{"opening", "freeze", "audio", "sync"} {
		report := qc.Report{Checks: []qc.Check{{Name: name}, {Name: "duration", OK: true}}}
		e := &Engine{}
		if _, _, ok, err := e.planRepair(context.Background(), db.Variant{}, report, renderManifest{}); err != nil || !ok {
			t.Errorf("%s unexpectedly skipped", name)
		}
		// A donor clip has nothing left to change after one CPU encode.
		again := db.Variant{RenderManifest: `{"qc_repairs":[{}]}`}
		if _, _, ok, _ := e.planRepair(context.Background(), again, report, renderManifest{}); ok {
			t.Errorf("%s encoded twice without a change", name)
		}
		report.Checks[1].OK = false
		if _, _, ok, _ := e.planRepair(context.Background(), db.Variant{}, report, renderManifest{}); ok {
			t.Errorf("%s with invalid duration accepted", name)
		}
	}
}

func TestQCRebuildMontageAndSecondVerdict(t *testing.T) {
	for _, test := range []struct {
		name      string
		failAgain bool
		status    string
		exports   int
		checks    int
	}{
		{"passes", false, "READY", 1, 2}, {"fails", true, "REVIEW_BUFFER", 0, 1 + db.MaxQCRepairs},
	} {
		t.Run(test.name, func(t *testing.T) {
			llmCalls := 0
			f := newMoneyFarm(t, func(string, int) string { llmCalls++; return storyReply("New map", plainCaption, 13) })
			f.measured = "64.6"
			ctx := context.Background()
			if err := f.Store.SetQCAutoRetry(ctx, f.topic.BrandID, true, regressNow); err != nil {
				t.Fatal(err)
			}
			gen, err := f.generateTopicVideos(ctx, f.topic.ID, 1)
			if err != nil || len(gen.Created) != 1 {
				t.Fatal(err, gen)
			}
			id := gen.Created[0]
			initial, err := f.Store.GetVariantView(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			var original topicStoryboard
			if err := json.Unmarshal([]byte(initial.ScriptJSON), &original); err != nil {
				t.Fatal(err)
			}
			calls := 0
			run := f.RunCmd
			f.RunCmd = func(ctx context.Context, name string, args ...string) (string, error) {
				out, err := run(ctx, name, args...)
				// Only the QC probe counts; advisory hints (blurdetect, silencedetect) run ffmpeg too.
				joined := strings.Join(args, " ")
				if hint := strings.Contains(joined, "blurdetect") || strings.Contains(joined, "silencedetect"); name == "ffmpeg" && !hint {
					calls++
					v, err := f.Store.GetVariantView(ctx, id)
					if err != nil || v.Status != "VALIDATING" || v.PubID != "" || v.QCStatus != db.QCPending {
						t.Fatal(err, v)
					}
					if calls == 1 || test.failAgain {
						out += "black_start:0 black_end:1 black_duration:1\n"
					}
				}
				return out, err
			}
			sum, err := f.runScoped(ctx, "boot", gen.Created, false)
			if err != nil || calls != test.checks || sum.PublicationsExported != test.exports {
				t.Fatal(err, calls, sum)
			}
			final, err := f.Store.GetVariantView(ctx, id)
			if err != nil || final.Status != test.status || test.failAgain && (final.QCStatus != db.QCFailed || final.PubID != "") {
				t.Fatal(err, final)
			}
			var manifest renderManifest
			if err := json.Unmarshal([]byte(final.RenderManifest), &manifest); err != nil || len(manifest.Cuts) == 0 || slices.Contains(original.ShotIDs, manifest.Cuts[0].Shot) {
				t.Fatal("the defective opening must be replaced by a spare shot", err, manifest.Cuts)
			}
			for i, id := range original.ShotIDs[1:] { // the other scenes keep their shots
				if !slices.ContainsFunc(manifest.Cuts, func(c renderCut) bool { return c.Scene == i+2 && c.Shot == id }) {
					t.Fatal("scene reshuffled", i+2, manifest.Cuts)
				}
			}
			spoken, _ := os.ReadFile(filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id, "tts.calls"))
			if string(spoken) != "." || llmCalls != 1 {
				t.Fatalf("a rebuild must reuse the checkpoints: tts=%q llm=%d", spoken, llmCalls)
			}
			req := readRequest(t, filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id, "request.json"))
			if req["ffmpeg_encoder"] != "libx264" {
				t.Fatal(req)
			}
		})
	}
}
