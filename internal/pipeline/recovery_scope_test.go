package pipeline

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

// A second factory process may produce while another process publishes.
// Startup, CLI and scheduler must not reset a live owner, even after 30 minutes.
func TestRecoveryScopeAcrossProcesses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if root := os.Getenv("FARMS_TEST_RECOVERY_ROOT"); root != "" {
		store, err := db.Open(filepath.Join(root, "data", "factory.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		o := PassOptions{Root: root, Store: store, LockPath: filepath.Join(root, "data", "factory.lock")}
		o.Config.DiskMinFreeGB = 1
		o.Config.HardwareDevice = "cpu"
		r, err := RecoverStartup(ctx, o)
		if err != nil || r != (db.StartupReport{}) {
			t.Fatal("attempt to recover an active stage", r, err)
		}
		mode := os.Getenv("FARMS_TEST_RECOVERY_MODE")
		if mode == "producer" {
			for _, stage := range []bool{false, true} {
				o.StageLock = stage
				if _, err := RunPass(ctx, o); !errors.Is(err, db.ErrDaemonAlreadyRunning) {
					t.Fatalf("producer lock not enforced (scheduler=%v): %v", stage, err)
				}
			}
			return
		}
		o.DryRun = mode == "dry"
		if o.DryRun {
			_, err = RunPass(ctx, o)
		} else {
			err = withLockedEngine(ctx, o, func(*Engine, string) error { return nil })
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}

	f := newMoneyFarm(t, nil)
	now := time.Now().UTC().Add(-time.Hour)
	lockPath := filepath.Join(f.Root, "data", "factory.lock")
	live := func(stage string) *db.StageLease {
		lease, err := f.Store.AcquireStageLease(ctx, lockPath, stage, 2*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = lease.Release() })
		return lease
	}
	publish := live(db.StagePublish)
	produce := live(db.StageProduce)
	if _, err := f.Store.UpsertScannedDevices(ctx, []db.ScannedDevice{{Serial: "TESTPHONE", State: "device", Model: "Test"}}, now); err != nil {
		t.Fatal(err)
	}
	dev, err := f.Store.GetDevice(ctx, "TESTPHONE")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := f.Store.LockDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Release()
	if ok, err := f.Store.ClaimDeviceBusy(ctx, dev.ID, now); err != nil || !ok {
		t.Fatal(err)
	}
	id := seedReadyVariant(t, f.Store, "https://youtu.be/dQw4w9WgXcQ", "brand_en", "temp/posted.mp4", now)
	pub, _, err := f.Store.CreateOrGetPublication(ctx, db.Publication{VariantID: id, AccountID: "acc_en", Platform: "tiktok", ScheduledAt: db.FormatTime(now)}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := f.Store.ClaimJob(ctx, db.TablePublications, pub.ID, "SCHEDULED", "PUBLISHING", "live", now); !ok || err != nil {
		t.Fatal(err)
	}
	if err = f.Store.MarkPublicationCommitPoint(ctx, pub.ID, now); err != nil {
		t.Fatal(err)
	}
	if err = f.Store.SetTopicStatus(ctx, f.topic.ID, db.TopicScouting, "", now); err != nil {
		t.Fatal(err)
	}
	probe := func(mode string, scouting bool) {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoveryScopeAcrossProcesses$")
		cmd.Env = append(os.Environ(), "FARMS_TEST_RECOVERY_ROOT="+f.Root, "FARMS_TEST_RECOVERY_MODE="+mode)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", mode, err, out)
		}
		v, err := f.Store.GetVariantView(ctx, id)
		if err != nil || v.PubStatus != "PUBLISHING" {
			t.Fatal("stole live submission", v.PubStatus, err)
		}
		d, err := f.Store.GetDevice(ctx, dev.ID)
		if err != nil || d.Status != "BUSY" {
			t.Fatal("stole busy phone", d.Status, err)
		}
		topic, err := f.Store.GetTopic(ctx, f.topic.ID)
		if err != nil || (topic.Status == db.TopicScouting) != scouting {
			t.Fatal("wrong recovery scope", mode, topic.Status, err)
		}
	}
	probe("producer", true)
	if err := produce.Release(); err != nil {
		t.Fatal(err)
	}
	probe("dry", true)
	probe("manual", false)
	if err := publish.Release(); err != nil {
		t.Fatal(err)
	}
	o := PassOptions{Root: f.Root, Store: f.Store, LockPath: lockPath}
	if _, err = RecoverStartup(ctx, o); err != nil {
		t.Fatal(err)
	}
	v, err := f.Store.GetVariantView(ctx, id)
	if err != nil || v.PubStatus != "NEEDS_HUMAN" {
		t.Fatal("must not resubmit", v.PubStatus, err)
	}
	if d, err := f.Store.GetDevice(ctx, dev.ID); err != nil || d.Status != "BUSY" {
		t.Fatal("provisioning still owns phone", d.Status, err)
	}
	if err = owner.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err = RecoverStartup(ctx, o); err != nil {
		t.Fatal(err)
	}
	if d, err := f.Store.GetDevice(ctx, dev.ID); err != nil || d.Status != "ONLINE" {
		t.Fatal("orphaned busy phone", d.Status, err)
	}
}
