package migrations

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestMigrationsCreateSchemaAndCatalog(t *testing.T) {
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
	if len(products) != len(catalog) {
		t.Fatalf("catalog contains %d products, want %d", len(products), len(catalog))
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.CreateRule != nil || users.DeleteRule != nil {
		t.Fatal("public user creation or deletion is still enabled")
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
}
