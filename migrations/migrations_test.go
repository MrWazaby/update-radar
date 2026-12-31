package migrations

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestMigrationsCreateSchema(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ClearBootstrap()
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"products", "subscriptions", "releases", "vulnerabilities", "product_vulnerabilities",
		"updates", "update_vulnerabilities", "debian_findings", "update_states", "status_history", "hosts",
		"host_packages", "inventory_imports", "notification_channels", "notification_deliveries",
		"ai_assessments", "source_states",
	} {
		if _, err := app.FindCollectionByNameOrId(name); err != nil {
			t.Errorf("missing collection %s: %v", name, err)
		}
	}
	products, err := app.FindRecordsByFilter("products", "", "-created", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(products) != 0 {
		t.Fatalf("expected no seeded catalog products, got %d", len(products))
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.CreateRule != nil || users.DeleteRule != nil {
		t.Fatal("public user creation or deletion is still enabled")
	}
	subscriptions, err := app.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		t.Fatal(err)
	}
	if field := subscriptions.Fields.GetByName("current_version"); field == nil {
		t.Error("subscriptions collection is missing the current_version field")
	}
	if field := subscriptions.Fields.GetByName("baseline_version"); field != nil {
		t.Error("subscriptions collection should not have the baseline_version field after migration")
	}
	channels, err := app.FindCollectionByNameOrId("notification_channels")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"secret_ref", "secret_ciphertext"} {
		field := channels.Fields.GetByName(name)
		if field == nil || !field.GetHidden() {
			t.Errorf("notification field %s is not hidden", name)
		}
	}
	questions, err := app.FindCollectionByNameOrId("ai_questions")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"internet_search", "references"} {
		if questions.Fields.GetByName(name) == nil {
			t.Errorf("AI question field %s is missing", name)
		}
	}
}

func TestRemoveCatalogDeletesOnlySeededProducts(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ClearBootstrap()
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	products, err := app.FindCollectionByNameOrId("products")
	if err != nil {
		t.Fatal(err)
	}
	seeded := core.NewRecord(products)
	seeded.Set("name", "OpenSSL")
	seeded.Set("slug", "openssl")
	seeded.Set("enabled", true)
	seeded.Set("ecosystem", "debian")
	if err := app.Save(seeded); err != nil {
		t.Fatal(err)
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	user := core.NewRecord(users)
	user.Set("email", "owner@example.com")
	user.SetPassword("test-password-123")
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	custom := core.NewRecord(products)
	custom.Set("name", "Custom OpenSSL")
	custom.Set("slug", "openssl-custom")
	custom.Set("owner", user.Id)
	custom.Set("enabled", true)
	custom.Set("ecosystem", "debian")
	if err := app.Save(custom); err != nil {
		t.Fatal(err)
	}
	if err := upRemoveCatalog(app); err != nil {
		t.Fatal(err)
	}
	remaining, err := app.FindRecordsByFilter("products", "", "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].GetString("slug") != "openssl-custom" {
		t.Fatalf("expected only the custom product to remain, got %d records", len(remaining))
	}
}
