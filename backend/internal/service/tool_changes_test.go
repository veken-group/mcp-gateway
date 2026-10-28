package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func catalogTool(name, description string) model.CatalogTool {
	raw, _ := json.Marshal(map[string]any{"name": name, "description": description, "inputSchema": map[string]any{"type": "object"}})
	return model.CatalogTool{Name: name, Definition: raw}
}
func observeTest(t *testing.T, g *Gateway, id uint, tools ...model.CatalogTool) model.Server {
	t.Helper()
	if g.Repo.HealthCfg == nil {
		g.Repo.HealthCfg = &infra.HealthCheckCfg{}
	}
	var server model.Server
	if err := g.Repo.DB.First(&server, id).Error; err != nil {
		t.Fatal(err)
	}
	normalized, err := model.NormalizeCatalog(tools)
	if err != nil {
		t.Fatal(err)
	}
	err = g.Repo.DB.Transaction(func(tx *gorm.DB) error {
		record := model.ToolSyncRecord{StartedAt: time.Now().UTC()}
		if err := g.observeCatalog(tx, &server, &record, normalized); err != nil {
			return err
		}
		return tx.Model(&server).Update("last_synced_at", time.Now().UTC()).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Repo.DB.First(&server, id).Error; err != nil {
		t.Fatal(err)
	}
	return server
}
func revisionTest(t *testing.T, g *Gateway, id uint) model.ToolCatalogRevision {
	t.Helper()
	var revision model.ToolCatalogRevision
	if err := g.Repo.DB.First(&revision, id).Error; err != nil {
		t.Fatal(err)
	}
	return revision
}
func TestCatalogPublicationLifecycle(t *testing.T) {
	g := virtualServiceGateway(t)
	g.NotificationSMTPEnabled = true
	source := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	if err := g.Repo.DB.Model(&source).Update("publish_mode", "manual").Error; err != nil {
		t.Fatal(err)
	}
	source = observeTest(t, g, source.Id, catalogTool("keep", "v1"), catalogTool("remove", "v1"))
	base := source.PublishedCatalogId
	if base == 0 || source.PendingCatalogId != 0 || revisionTest(t, g, base).NotificationStatus != "skipped" {
		t.Fatal("first sync did not auto-publish baseline")
	}
	var keep model.Tool
	g.Repo.DB.Where("server_id=? AND name='keep'", source.Id).First(&keep)
	g.Repo.DB.Model(&keep).Update("enabled", false)
	source = observeTest(t, g, source.Id, catalogTool("keep", "v2"), catalogTool("new", "v1"))
	pending := source.PendingCatalogId
	if pending == 0 || source.PublishedCatalogId != base {
		t.Fatal("manual sync changed live directory")
	}
	change := revisionTest(t, g, pending)
	if change.Added != 1 || change.Updated != 1 || change.Removed != 1 || change.NotificationStatus != "queued" || change.NotificationPublished {
		t.Fatalf("bad revision: %+v", change)
	}
	detail, err := g.ToolChangeDetail(context.Background(), pending)
	if err != nil || !detail.CanPublish || len(detail.PublishChanges) != 3 {
		t.Fatalf("bad detail: %+v %v", detail, err)
	}
	same := observeTest(t, g, source.Id, catalogTool("new", "v1"), catalogTool("keep", "v2"))
	if same.LatestCatalogId != pending {
		t.Fatal("repeated observation created duplicate mail/revision")
	}
	source = observeTest(t, g, source.Id, catalogTool("keep", "v3"), catalogTool("new", "v1"))
	latest := source.PendingCatalogId
	if latest == pending || revisionTest(t, g, pending).Status != "superseded" {
		t.Fatal("old pending not superseded")
	}
	detail, err = g.ToolChangeDetail(context.Background(), latest)
	if err != nil || len(detail.Changes) != 1 || len(detail.PublishChanges) != 3 {
		t.Fatal("discovery and publication diffs confused")
	}
	if _, err := g.PublishTools(context.Background(), source.Id, pending); err == nil {
		t.Fatal("stale publication accepted")
	}
	sourcePtr, err := g.PublishTools(context.Background(), source.Id, latest)
	if err != nil {
		t.Fatal(err)
	}
	if sourcePtr.PendingCatalogId != 0 || sourcePtr.PublishedCatalogId != latest {
		t.Fatal("publication pointers incorrect")
	}
	history, err := g.ToolChangeDetail(context.Background(), latest)
	if err != nil || len(history.PublishChanges) != 3 || len(history.CurrentChanges) != 0 {
		t.Fatal("actual publication diff was not retained")
	}
	older, err := g.ToolChangeDetail(context.Background(), pending)
	if err != nil || older.CanPublish || len(older.CurrentChanges) != 1 {
		t.Fatalf("superseded version should compare against current catalog: %+v %v", older, err)
	}
	var published model.Tool
	g.Repo.DB.First(&published, keep.Id)
	if published.Enabled || published.Id != keep.Id || published.Definition == keep.Definition {
		t.Fatal("publication failed to preserve switches/IDs or update definition")
	}
	var deleted int64
	g.Repo.DB.Model(&model.Tool{}).Where("server_id=? AND name='remove'", source.Id).Count(&deleted)
	if deleted != 0 {
		t.Fatal("removed tool still exposed")
	}
	if revisionTest(t, g, latest).NotificationStatus != "queued" {
		t.Fatal("manual publication changed email queue")
	}
	if _, err := g.PublishTools(context.Background(), source.Id, latest); err == nil {
		t.Fatal("duplicate publish accepted")
	}
}
func TestCatalogRevertEmptyAndAutomaticMode(t *testing.T) {
	g := virtualServiceGateway(t)
	source := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	if err := g.Repo.DB.Model(&source).Update("publish_mode", "manual").Error; err != nil {
		t.Fatal(err)
	}
	source = observeTest(t, g, source.Id)
	baseline := source.PublishedCatalogId
	source = observeTest(t, g, source.Id)
	if source.PublishedCatalogId != baseline {
		t.Fatal("empty first directory repeated baseline")
	}
	source = observeTest(t, g, source.Id, catalogTool("one", "v1"))
	pending := source.PendingCatalogId
	source = observeTest(t, g, source.Id)
	if source.PendingCatalogId != 0 || revisionTest(t, g, pending).Status != "superseded" {
		t.Fatal("upstream revert left stale pending")
	}
	source = observeTest(t, g, source.Id, catalogTool("one", "v2"))
	pending = source.PendingCatalogId
	if err := g.Repo.DB.Model(&source).Update("publish_mode", "auto").Error; err != nil {
		t.Fatal(err)
	}
	source = observeTest(t, g, source.Id, catalogTool("one", "v2"))
	if source.PendingCatalogId != 0 || source.PublishedCatalogId != pending {
		t.Fatal("automatic mode did not publish unchanged pending")
	}
}
func TestCatalogUpgradeAndRollback(t *testing.T) {
	g := virtualServiceGateway(t)
	g.NotificationSMTPEnabled = true
	source := virtualServiceServer(t, g.Repo.DB, "Old", "old", true)
	if err := g.Repo.DB.Model(&source).Update("publish_mode", "manual").Error; err != nil {
		t.Fatal(err)
	}
	virtualServiceTool(t, g.Repo.DB, source, "keep", false)
	source = observeTest(t, g, source.Id, catalogTool("keep", "new"))
	if source.PendingCatalogId == 0 || revisionTest(t, g, source.PublishedCatalogId).NotificationStatus != "skipped" {
		t.Fatal("legacy live directory was not preserved")
	}
	var count int64
	g.Repo.DB.Model(&model.ToolCatalogRevision{}).Count(&count)
	normalized, _ := model.NormalizeCatalog([]model.CatalogTool{catalogTool("other", "v1")})
	fail := errors.New("rollback")
	err := g.Repo.DB.Transaction(func(tx *gorm.DB) error {
		if err := g.observeCatalog(tx, &source, &model.ToolSyncRecord{}, normalized); err != nil {
			return err
		}
		return fail
	})
	if !errors.Is(err, fail) {
		t.Fatal(err)
	}
	var after int64
	g.Repo.DB.Model(&model.ToolCatalogRevision{}).Count(&after)
	if after != count {
		t.Fatal("revision escaped rolled-back transaction")
	}
}

func TestInitializeCatalogBaselinesPreservesLiveDirectory(t *testing.T) {
	g := virtualServiceGateway(t)
	source := virtualServiceServer(t, g.Repo.DB, "Existing", "existing", true)
	tool := virtualServiceTool(t, g.Repo.DB, source, "kept", false)
	// SQLite adds nullable columns to legacy rows even though Go reads them as zero.
	if err := g.Repo.DB.Model(&model.Server{}).Where("id=?", source.Id).UpdateColumn("latest_catalog_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	empty := virtualServiceServer(t, g.Repo.DB, "Never synced", "never", true)
	for i := 0; i < 2; i++ {
		if err := g.initializeCatalogBaselines(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var updated model.Server
	g.Repo.DB.First(&updated, source.Id)
	if updated.PublishedCatalogId == 0 || updated.PendingCatalogId != 0 {
		t.Fatalf("baseline missing: %+v", updated)
	}
	baseline := revisionTest(t, g, updated.PublishedCatalogId)
	if !baseline.Baseline || baseline.NotificationStatus != "skipped" || len(baseline.Snapshot) != 1 {
		t.Fatal("baseline content/notification incorrect")
	}
	var count int64
	g.Repo.DB.Model(&model.ToolCatalogRevision{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate baselines")
	}
	var actual model.Tool
	g.Repo.DB.First(&actual, tool.Id)
	if actual.Enabled || actual.Definition != tool.Definition {
		t.Fatal("baseline changed live tool")
	}
	var untouched model.Server
	g.Repo.DB.First(&untouched, empty.Id)
	if untouched.PublishedCatalogId != 0 {
		t.Fatal("unsynchronized server was initialized")
	}
}
