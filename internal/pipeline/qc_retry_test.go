package pipeline

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/qc"
)

func TestRepairableQCOnly(t *testing.T) {
	for _, name := range []string{"opening", "freeze", "audio", "sync"} {
		report := qc.Report{Checks: []qc.Check{{Name: name}, {Name: "duration", OK: true}}}
		if _, ok := repairScript(db.Variant{}, report); !ok {
			t.Errorf("%s unexpectedly skipped", name)
		}
		report.Checks[1].OK = false
		if _, ok := repairScript(db.Variant{}, report); ok {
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
	}{
		{"passes", false, "READY", 1}, {"fails", true, "REVIEW_BUFFER", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newMoneyFarm(t, func(string, int) string { return storyReply("New map", plainCaption, 13) })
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
			if err != nil || calls != 2 || sum.PublicationsExported != test.exports {
				t.Fatal(err, calls, sum)
			}
			final, err := f.Store.GetVariantView(ctx, id)
			if err != nil || final.Status != test.status || test.failAgain && (final.QCStatus != db.QCFailed || final.PubID != "") {
				t.Fatal(err, final)
			}
			var manifest renderManifest
			if err := json.Unmarshal([]byte(final.RenderManifest), &manifest); err != nil || len(manifest.Cuts) == 0 || manifest.Cuts[0].Shot != original.ShotIDs[1] {
				t.Fatal(err, manifest.Cuts)
			}
			req := readRequest(t, filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id, "request.json"))
			if req["ffmpeg_encoder"] != "libx264" {
				t.Fatal(req)
			}
		})
	}
}
