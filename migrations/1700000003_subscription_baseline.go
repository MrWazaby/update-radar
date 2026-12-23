package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upSubscriptionBaseline, downSubscriptionBaseline, "1700000003_subscription_baseline.go")
}

func upSubscriptionBaseline(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("baseline_version") == nil {
		addFields(collection, text("baseline_version", 255, false))
	}
	return txApp.Save(collection)
}

func downSubscriptionBaseline(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	collection.Fields.RemoveByName("baseline_version")
	return txApp.Save(collection)
}
