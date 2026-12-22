package migrations

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

var removedCatalogSlugs = []string{"openssl", "postgresql", "redis", "caddy", "curl", "git", "nginx", "nodejs"}

func init() {
	migrations.Register(upRemoveCatalog, downRemoveCatalog, "1700000002_remove_catalog.go")
}

func upRemoveCatalog(txApp core.App) error {
	products, err := txApp.FindCollectionByNameOrId("products")
	if err != nil {
		return err
	}
	for _, slug := range removedCatalogSlugs {
		record, err := txApp.FindFirstRecordByData(products, "slug", slug)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if record.GetString("owner") != "" {
			continue
		}
		packages, err := txApp.FindRecordsByFilter("host_packages", "matched_product = {:product}", "", 0, 0, dbx.Params{"product": record.Id})
		if err != nil {
			return err
		}
		for _, item := range packages {
			item.Set("matched_product", "")
			item.Set("match_confidence", "unmatched")
			if err := txApp.Save(item); err != nil {
				return err
			}
		}
		if err := txApp.Delete(record); err != nil {
			return err
		}
	}
	return nil
}

func downRemoveCatalog(txApp core.App) error {
	return nil
}
