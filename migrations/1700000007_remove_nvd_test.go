package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

type nvdMigrationFixture struct {
	user                *core.Record
	product             *core.Record
	nvdVulnerability    *core.Record
	debianVulnerability *core.Record
	nvdUpdate           *core.Record
	mergedUpdate        *core.Record
	githubUpdate        *core.Record
}

func migrationFixtureRecord(t *testing.T, app core.App, collection string, fields map[string]any) *core.Record {
	t.Helper()
	model, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	record := core.NewRecord(model)
	for name, value := range fields {
		record.Set(name, value)
	}
	if err := app.Save(record); err != nil {
		t.Fatalf("save %s: %v", collection, err)
	}
	return record
}

func newNVDMigrationFixture(t *testing.T, app core.App) nvdMigrationFixture {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	user := core.NewRecord(users)
	user.Set("email", "migration@example.com")
	user.SetPassword("test-password-123")
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	save := func(collection string, fields map[string]any) *core.Record {
		return migrationFixtureRecord(t, app, collection, fields)
	}
	now := types.NowDateTime()
	product := save("products", map[string]any{"name": "OpenSSL", "slug": "openssl-migration", "enabled": true, "ecosystem": "debian"})
	vulnerability := func(source string) *core.Record {
		return save("vulnerabilities", map[string]any{
			"cve_id": "CVE-2026-0001", "published": now, "modified": now, "severity": "high", "source": source, "source_url": "https://example.com/" + source,
		})
	}
	nvdVulnerability := vulnerability("nvd")
	nvdVulnerability.Set("severity", "critical")
	if err := app.Save(nvdVulnerability); err != nil {
		t.Fatal(err)
	}
	debianVulnerability := vulnerability("debian")
	update := func(dedupe, kind string, evidence []map[string]any) *core.Record {
		return save("updates", map[string]any{
			"product": product.Id, "title": dedupe, "kind": kind, "severity": "high", "dedupe_key": dedupe,
			"first_seen": now, "last_seen": now, "evidence": evidence,
		})
	}
	nvdEvidence := map[string]any{"kind": "cve", "source": "nvd", "source_id": "CVE-2026-0001", "confidence": "high"}
	debianEvidence := map[string]any{"kind": "debian", "source": "debian", "source_id": "CVE-2026-0001", "confidence": "high", "release": "bookworm"}
	githubEvidence := map[string]any{"kind": "release", "source": "github", "source_id": "1", "confidence": "high"}
	nvdUpdate := update(product.Id+":security:nvd:CVE-2026-0001", "security", []map[string]any{nvdEvidence})
	mergedUpdate := update(product.Id+":security:nvd:CVE-2026-0001:merged", "security", []map[string]any{nvdEvidence, debianEvidence})
	mergedUpdate.Set("target_version", "3.0.16-1")
	mergedUpdate.Set("severity", "critical")
	if err := app.Save(mergedUpdate); err != nil {
		t.Fatal(err)
	}
	githubUpdate := update(product.Id+":release:github:1", "release", []map[string]any{githubEvidence})
	save("product_vulnerabilities", map[string]any{"product": product.Id, "vulnerability": nvdVulnerability.Id, "matching_confidence": "low", "source_reference": "https://nvd.nist.gov/vuln/detail/CVE-2026-0001"})
	save("product_vulnerabilities", map[string]any{"product": product.Id, "vulnerability": debianVulnerability.Id, "matching_confidence": "high", "source_reference": "https://security-tracker.debian.org/tracker/CVE-2026-0001"})
	for _, link := range []struct {
		update        *core.Record
		vulnerability *core.Record
	}{{nvdUpdate, nvdVulnerability}, {mergedUpdate, nvdVulnerability}, {mergedUpdate, debianVulnerability}} {
		save("update_vulnerabilities", map[string]any{"update": link.update.Id, "vulnerability": link.vulnerability.Id, "confidence": "high"})
	}
	for _, item := range []struct {
		update *core.Record
		source string
	}{{nvdUpdate, "nvd"}, {mergedUpdate, "debian"}} {
		save("update_states", map[string]any{"user": user.Id, "update": item.update.Id, "status": "to_check", "updated_time": now})
		save("status_history", map[string]any{"user": user.Id, "update": item.update.Id, "new_status": "to_check", "timestamp": now})
		save("ai_assessments", map[string]any{
			"update": item.update.Id, "model": "test-model", "prompt_version": "v1", "input_hash": strings.Repeat("a", 64),
			"urgency": "high", "confidence": "medium", "rationale": item.source, "recommended_action": "Review", "timestamp": now,
		})
		save("ai_questions", map[string]any{"user": user.Id, "update": item.update.Id, "question": "Question", "answer": item.source, "model": "test-model", "timestamp": now})
	}
	channel := save("notification_channels", map[string]any{
		"user": user.Id, "name": "Test", "type": "ntfy", "server_url": "https://example.com", "secret_ref": "ref", "secret_ciphertext": "ciphertext", "enabled": true,
	})
	for _, item := range []*core.Record{nvdUpdate, mergedUpdate} {
		save("notification_deliveries", map[string]any{"channel": channel.Id, "update": item.Id, "event_type": "security", "status": "delivered", "timestamp": now})
	}
	save("debian_findings", map[string]any{
		"product": product.Id, "update": mergedUpdate.Id, "finding_id": "CVE-2026-0001", "cve_id": "CVE-2026-0001",
		"release_name": "bookworm", "status": "resolved", "tracker_url": "https://security-tracker.debian.org/tracker/CVE-2026-0001",
		"source_url": "https://example.com/debian", "source_time": now, "payload_hash": strings.Repeat("d", 64),
	})
	save("source_states", map[string]any{"source": "nvd", "product_scope": "", "health": "healthy"})
	save("source_states", map[string]any{"source": "debian", "product_scope": "", "health": "healthy"})
	return nvdMigrationFixture{
		user: user, product: product, nvdVulnerability: nvdVulnerability, debianVulnerability: debianVulnerability,
		nvdUpdate: nvdUpdate, mergedUpdate: mergedUpdate, githubUpdate: githubUpdate,
	}
}

func requireMigrationCount(t *testing.T, app core.App, collection string, expression dbx.Expression, expected int) {
	t.Helper()
	count, err := app.CountRecords(collection, expression)
	if err != nil {
		t.Fatal(err)
	}
	if count != int64(expected) {
		t.Fatalf("%s count = %d, want %d", collection, count, expected)
	}
}

func TestRemoveNVDCleansSourceDataAndPreservesMergedEvidence(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ClearBootstrap()
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	fixture := newNVDMigrationFixture(t, app)
	if err := upRemoveNVD(app); err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindRecordById("vulnerabilities", fixture.nvdVulnerability.Id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("NVD vulnerability still exists: %v", err)
	}
	if _, err := app.FindRecordById("vulnerabilities", fixture.debianVulnerability.Id); err != nil {
		t.Fatalf("Debian vulnerability was removed: %v", err)
	}
	if _, err := app.FindRecordById("updates", fixture.nvdUpdate.Id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("NVD-only update still exists: %v", err)
	}
	for _, collection := range []string{"ai_questions", "ai_assessments", "notification_deliveries", "update_states", "status_history", "update_vulnerabilities"} {
		requireMigrationCount(t, app, collection, dbx.HashExp{"update": fixture.nvdUpdate.Id}, 0)
	}
	requireMigrationCount(t, app, "product_vulnerabilities", dbx.HashExp{"vulnerability": fixture.nvdVulnerability.Id}, 0)
	requireMigrationCount(t, app, "product_vulnerabilities", dbx.HashExp{"vulnerability": fixture.debianVulnerability.Id}, 1)
	requireMigrationCount(t, app, "update_vulnerabilities", dbx.HashExp{"vulnerability": fixture.nvdVulnerability.Id}, 0)
	requireMigrationCount(t, app, "update_vulnerabilities", dbx.HashExp{"update": fixture.mergedUpdate.Id}, 1)
	requireMigrationCount(t, app, "source_states", dbx.HashExp{"source": "nvd"}, 0)
	requireMigrationCount(t, app, "source_states", dbx.HashExp{"source": "debian"}, 1)
	requireMigrationCount(t, app, "debian_findings", dbx.HashExp{"update": fixture.mergedUpdate.Id}, 1)
	for _, collection := range []string{"ai_questions", "ai_assessments"} {
		requireMigrationCount(t, app, collection, dbx.HashExp{"update": fixture.mergedUpdate.Id}, 0)
	}
	for _, collection := range []string{"update_states", "status_history", "notification_deliveries"} {
		requireMigrationCount(t, app, collection, dbx.HashExp{"update": fixture.mergedUpdate.Id}, 1)
	}
	merged, err := app.FindRecordById("updates", fixture.mergedUpdate.Id)
	if err != nil {
		t.Fatal(err)
	}
	if merged.GetString("dedupe_key") != fixture.product.Id+":security:3.0.16-1" || merged.GetString("severity") != "high" {
		t.Fatalf("merged update retained NVD metadata: dedupe %q severity %q", merged.GetString("dedupe_key"), merged.GetString("severity"))
	}
	evidence, err := migrationEvidence(merged)
	if err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 1 || evidence[0]["source"] != "debian" {
		t.Fatalf("merged evidence was not cleaned: %#v", evidence)
	}
	github, err := app.FindRecordById("updates", fixture.githubUpdate.Id)
	if err != nil {
		t.Fatal(err)
	}
	githubEvidence, err := migrationEvidence(github)
	if err != nil || len(githubEvidence) != 1 || githubEvidence[0]["source"] != "github" {
		t.Fatalf("GitHub evidence changed: %#v, %v", githubEvidence, err)
	}
	if err := upRemoveNVD(app); err != nil {
		t.Fatalf("cleanup is not idempotent: %v", err)
	}
}
