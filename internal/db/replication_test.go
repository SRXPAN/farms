package db_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/migrations"
)

func TestReplicationRulesHitsAndRecords(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	bSrc, err := store.CreateBrand(ctx, db.Brand{Slug: "us-src", Name: "US Source", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	bTgt, err := store.CreateBrand(ctx, db.Brand{Slug: "es-tgt", Name: "ES Target", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "Europe/Madrid"}, now)
	if err != nil {
		t.Fatal(err)
	}

	// Self-replication must fail.
	if _, err := store.UpsertReplicationRule(ctx, db.ReplicationRule{
		SourceBrandID: bSrc.ID, TargetBrandID: bSrc.ID, MinViews24h: 5000, MinViews48h: 10000, Enabled: true,
	}, now); err == nil {
		t.Fatal("expected error for self-replication rule")
	}

	rule, err := store.UpsertReplicationRule(ctx, db.ReplicationRule{
		SourceBrandID: bSrc.ID, TargetBrandID: bTgt.ID, MinViews24h: 5000, MinViews48h: 10000, Enabled: true,
	}, now)
	if err != nil || !rule.Enabled || rule.MinViews24h != 5000 {
		t.Fatalf("UpsertReplicationRule: %+v err=%v", rule, err)
	}
	updated, err := store.UpsertReplicationRule(ctx, db.ReplicationRule{
		SourceBrandID: bSrc.ID, TargetBrandID: bTgt.ID, MinViews24h: 7500, MinViews48h: 12000, Enabled: false,
	}, now.Add(time.Minute))
	if err != nil || updated.ID != rule.ID || updated.Enabled || updated.MinViews24h != 7500 {
		t.Fatalf("UpsertReplicationRule update: %+v err=%v", updated, err)
	}
	rules, err := store.ListReplicationRules(ctx)
	if err != nil || len(rules) != 1 || rules[0].MinViews48h != 12000 {
		t.Fatalf("ListReplicationRules: %+v err=%v", rules, err)
	}

	// Create topic publications: one 24h hit, one 48h+ hit, one below threshold, one private.
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: bSrc.ID, Platform: "youtube", Handle: "@src"}, now)
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, bSrc.ID, "AI Agents", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	tgtTopic, err := store.CreateTopic(ctx, bTgt.ID, "AI Agents ES", nil, now)
	if err != nil {
		t.Fatal(err)
	}

	mkTopicPub := func(angle, vis string, pubAt time.Time) (db.Variant, db.Publication) {
		v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: "{}", Preset: monetize.Short40, AngleTitle: angle}, pubAt)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := store.CreateOrGetPublication(ctx, db.Publication{
			VariantID: v.ID, AccountID: acc.ID, Platform: "youtube", ScheduledAt: db.FormatTime(pubAt),
		}, pubAt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED',studio_visibility=?,published_at=? WHERE id=?`, vis, db.FormatTime(pubAt), p.ID); err != nil {
			t.Fatal(err)
		}
		return v, p
	}

	v24, p24 := mkTopicPub("24h Hook", "public", now.Add(-30*time.Hour))
	v48, p48 := mkTopicPub("48h Slow Burn", "public", now.Add(-55*time.Hour))
	_, pLow := mkTopicPub("Low Views", "public", now.Add(-30*time.Hour))
	_, pPriv := mkTopicPub("Private Hit", "private", now.Add(-30*time.Hour))

	if err := store.SaveMetric(ctx, p24.ID, db.Metric{Views: i64(6000)}, nil, now.Add(-6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, p48.ID, db.Metric{Views: i64(11000)}, nil, now.Add(-5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, pLow.ID, db.Metric{Views: i64(1200)}, nil, now.Add(-6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`INSERT INTO publication_metrics(publication_id,views,clicks,collected_at,origin) VALUES(?,50000,0,?,'extractor')`, pPriv.ID, db.FormatTime(now.Add(-6*time.Hour))); err != nil {
		t.Fatal(err)
	}

	hits, err := store.ListPublicHits(ctx, 5000, 10000, 20)
	if err != nil || len(hits) != 2 {
		t.Fatalf("ListPublicHits: len=%d hits=%+v err=%v", len(hits), hits, err)
	}
	if hits[0].PublicationID != p48.ID || hits[0].Views != 11000 || hits[0].AngleTitle != "48h Slow Burn" || hits[0].AgeHours != 50 {
		t.Fatalf("unexpected top hit: %+v", hits[0])
	}
	if hits[1].PublicationID != p24.ID || hits[1].Views != 6000 || hits[1].AngleTitle != "24h Hook" || hits[1].TopicID != topic.ID {
		t.Fatalf("unexpected second hit: %+v", hits[1])
	}

	// Record PENDING -> CREATED replication and verify ClonedBrands + GetReplicationBySourceAndTarget.
	pending, err := store.RecordReplication(ctx, db.VariantReplication{
		SourcePublicationID: p24.ID,
		SourceVariantID:     v24.ID,
		TargetBrandID:       bTgt.ID,
		TargetLanguage:      "es-ES",
		Status:              "PENDING",
	}, now)
	if err != nil || pending.Status != "PENDING" || pending.TargetVariantID != "" {
		t.Fatalf("RecordReplication pending: %+v err=%v", pending, err)
	}
	vTgt, err := store.CreateStoryboard(ctx, tgtTopic, db.Storyboard{Script: "{}", Preset: monetize.Short40, AngleTitle: "24h Hook ES"}, now)
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.RecordReplication(ctx, db.VariantReplication{
		SourcePublicationID: p24.ID,
		SourceVariantID:     v24.ID,
		TargetBrandID:       bTgt.ID,
		TargetVariantID:     vTgt.ID,
		TargetLanguage:      "es-ES",
		Status:              "CREATED",
	}, now.Add(time.Minute))
	if err != nil || created.ID != pending.ID || created.Status != "CREATED" || created.TargetVariantID != vTgt.ID {
		t.Fatalf("RecordReplication created: %+v err=%v", created, err)
	}

	got, err := store.GetReplicationBySourceAndTarget(ctx, p24.ID, bTgt.ID)
	if err != nil || got.TargetVariantID != vTgt.ID {
		t.Fatalf("GetReplicationBySourceAndTarget: %+v err=%v", got, err)
	}
	list, err := store.ListReplications(ctx, 10)
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListReplications: %+v err=%v", list, err)
	}
	_ = v48

	hits, err = store.ListPublicHits(ctx, 5000, 10000, 20)
	if err != nil || len(hits) != 2 || len(hits[1].ClonedBrands) != 1 || hits[1].ClonedBrands[0] != bTgt.ID {
		t.Fatalf("expected ClonedBrands=[%s] on p24, got %+v err=%v", bTgt.ID, hits, err)
	}

	if err := store.DeleteReplicationRule(ctx, rule.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteReplicationRule(ctx, rule.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows on repeated delete, got %v", err)
	}
}
