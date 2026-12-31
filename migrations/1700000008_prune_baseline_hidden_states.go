package migrations

import (
	"strings"

	"github.com/MrWazaby/update-radar/internal/version"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upPruneBaselineHiddenStates, downPruneBaselineHiddenStates, "1700000008_prune_baseline_hidden_states.go")
}

func upPruneBaselineHiddenStates(txApp core.App) error {
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "enabled = true && baseline_version != ''", "", 0, 0)
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		product, err := txApp.FindRecordById("products", subscription.GetString("product"))
		if err != nil {
			continue
		}
		baseline := strings.TrimSpace(subscription.GetString("baseline_version"))
		ecosystem := product.GetString("ecosystem")
		userID := subscription.GetString("user")
		updates, err := txApp.FindRecordsByFilter("updates", "product = {:product}", "", 0, 0, dbx.Params{"product": product.Id})
		if err != nil {
			return err
		}
		for _, update := range updates {
			if migrationBaselineAllowsUpdate(baseline, update.GetString("kind"), update.GetString("target_version"), ecosystem) {
				continue
			}
			states, err := txApp.FindRecordsByFilter("update_states", "user = {:user} && update = {:update} && status = 'to_check'", "", 0, 0, dbx.Params{"user": userID, "update": update.Id})
			if err != nil {
				return err
			}
			for _, state := range states {
				history, err := txApp.FindRecordsByFilter("status_history", "user = {:user} && update = {:update}", "", 0, 0, dbx.Params{"user": userID, "update": update.Id})
				if err != nil {
					return err
				}
				for _, item := range history {
					if err := txApp.Delete(item); err != nil {
						return err
					}
				}
				if err := txApp.Delete(state); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func downPruneBaselineHiddenStates(txApp core.App) error {
	return nil
}

func migrationBaselineAllowsUpdate(baseline, kind, targetVersion, ecosystem string) bool {
	if kind != "release" && kind != "security" {
		return true
	}
	baseline = strings.TrimSpace(baseline)
	targetVersion = strings.TrimSpace(targetVersion)
	if baseline == "" {
		return true
	}
	if targetVersion == "" {
		return kind == "release"
	}
	comparison, err := version.Compare(targetVersion, baseline, version.Ecosystem(ecosystem))
	if err != nil {
		return true
	}
	return comparison > 0
}
