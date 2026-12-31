package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upSubscriptionDebianRelease, downSubscriptionDebianRelease, "1700000012_subscription_debian_release.go")
}

func upSubscriptionDebianRelease(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("debian_release") == nil {
		addFields(collection, text("debian_release", 100, false))
	}
	return txApp.Save(collection)
}

func downSubscriptionDebianRelease(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	collection.Fields.RemoveByName("debian_release")
	return txApp.Save(collection)
}
