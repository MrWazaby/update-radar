package migrations

import (
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upBackfillCurrentVersion, downBackfillCurrentVersion, "1700000011_backfill_current_version.go")
}

func upBackfillCurrentVersion(txApp core.App) error {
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
	return nil
}

func downBackfillCurrentVersion(txApp core.App) error {
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "current_version != ''", "", 0, 0, dbx.Params{})
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		if subscription.GetString("current_version") == subscription.GetString("baseline_version") {
			subscription.Set("current_version", "")
			if err := txApp.Save(subscription); err != nil {
				return err
			}
		}
	}
	return nil
}
