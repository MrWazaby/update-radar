package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upSubscriptionCurrentVersion, downSubscriptionCurrentVersion, "1700000009_subscription_current_version.go")
}

func upSubscriptionCurrentVersion(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("current_version") == nil {
		addFields(collection, text("current_version", 255, false))
	}
	return txApp.Save(collection)
}

func downSubscriptionCurrentVersion(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	collection.Fields.RemoveByName("current_version")
	return txApp.Save(collection)
}
