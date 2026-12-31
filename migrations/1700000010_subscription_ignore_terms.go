package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upSubscriptionIgnoreTerms, downSubscriptionIgnoreTerms, "1700000010_subscription_ignore_terms.go")
}

func upSubscriptionIgnoreTerms(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("ignore_terms") == nil {
		addFields(collection, text("ignore_terms", 500, false))
	}
	return txApp.Save(collection)
}

func downSubscriptionIgnoreTerms(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	collection.Fields.RemoveByName("ignore_terms")
	return txApp.Save(collection)
}
