package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upAIQuestions, downAIQuestions, "1700000004_ai_questions.go")
}

func upAIQuestions(txApp core.App) error {
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	updates, err := txApp.FindCollectionByNameOrId("updates")
	if err != nil {
		return err
	}
	questions := ownerCollection("ai_questions")
	addFields(questions,
		relation("user", users.Id, true, true),
		relation("update", updates.Id, true, true),
		text("question", 2000, true),
		text("answer", 4000, true),
		text("model", 120, true),
		date("timestamp", true),
	)
	questions.AddIndex("idx_ai_questions_update", false, "user,update,timestamp", "")
	return saveCollection(txApp, questions)
}

func downAIQuestions(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("ai_questions")
	if err != nil {
		return nil
	}
	return txApp.Delete(collection)
}
