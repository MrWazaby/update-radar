package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upUserAIPrefs, downUserAIPrefs, "1700000005_user_ai_prefs.go")
}

func upUserAIPrefs(txApp core.App) error {
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	prefs := ownerCollection("user_preferences")
	addFields(prefs,
		relation("user", users.Id, true, true),
		text("ai_provider", 50, false),
		text("ai_model", 120, false),
		text("ai_base_url", 2000, false),
		hiddenText("ai_api_key_ciphertext", 8192, false),
		boolean("ai_api_key_configured"),
	)
	prefs.AddIndex("idx_user_preferences_user", true, "user", "")
	return saveCollection(txApp, prefs)
}

func downUserAIPrefs(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("user_preferences")
	if err != nil {
		return nil
	}
	return txApp.Delete(collection)
}
