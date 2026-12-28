package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"farms/internal/db"
	"farms/internal/runner"
)

// The installed program comes without the download by a link and without transcription. A power cut of the pilot of R8
// left a video there half made, because every pass gave up on the first missing part before it came to the montage.
func TestMissingDownloaderDoesNotStopTheMontage(t *testing.T) {
	f := newMoneyFarm(t, func(_ string, n int) string { return storyReply(fmt.Sprintf("Angle %d", n), plainCaption, 13) })
	for _, name := range []string{"yt_dlp", "faster_whisper"} {
		if err := os.RemoveAll(filepath.Join(f.Root, "adapters", "ingestion", name)); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	pass := func(boot string) (RunSummary, error) {
		if gen, err := f.generateTopicVideos(ctx, f.topic.ID, 1); err != nil || len(gen.Created) != 1 {
			t.Fatalf("%+v %v", gen, err)
		}
		return f.RunOnce(ctx, boot, false)
	}
	if sum, err := pass("nothing-to-load"); err != nil || sum.VariantsRendered != 1 {
		t.Fatalf("a part nobody needs stopped the pass: %+v %v", sum, err)
	}
	if _, err := f.Store.Writer().Exec(`INSERT INTO sources(id,origin_platform,external_id,url,status,created_at,updated_at) VALUES('src_waits','youtube','waits','https://youtu.be/waits','PENDING',?,?)`,
		db.FormatTime(regressNow), db.FormatTime(regressNow)); err != nil {
		t.Fatal(err)
	}
	if sum, err := pass("a-source-waits"); runner.IsMissingPart(err) == nil || sum.VariantsRendered != 1 {
		t.Fatalf("the montage must go on and the missing part must be named: %+v %v", sum, err)
	}
}
