package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upRemoveBaselineVersion, downRemoveBaselineVersion, "1700000013_remove_baseline_version.go")
}

func upRemoveBaselineVersion(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	field := collection.Fields.GetByName("baseline_version")
	if field == nil {
		return nil
	}
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "current_version = '' && baseline_version != ''", "", 0, 0)
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		subscription.Set("current_version", subscription.GetString("baseline_version"))
		if err := txApp.Save(subscription); err != nil {
			return err
		}
	}
	collection.Fields.RemoveByName("baseline_version")
	return txApp.Save(collection)
}

func downRemoveBaselineVersion(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("subscriptions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("baseline_version") == nil {
		addFields(collection, text("baseline_version", 255, false))
	}
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "baseline_version = '' && current_version != ''", "", 0, 0)
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		subscription.Set("baseline_version", subscription.GetString("current_version"))
		if err := txApp.Save(subscription); err != nil {
			return err
		}
	}
	return txApp.Save(collection)
}
