package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upAIQuestionInternetSearch, downAIQuestionInternetSearch, "1700000006_ai_question_internet_search.go")
}

func upAIQuestionInternetSearch(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("ai_questions")
	if err != nil {
		return err
	}
	if collection.Fields.GetByName("internet_search") == nil {
		addFields(collection, boolean("internet_search"))
	}
	if collection.Fields.GetByName("references") == nil {
		addFields(collection, json("references", 65536))
	}
	return txApp.Save(collection)
}

func downAIQuestionInternetSearch(txApp core.App) error {
	collection, err := txApp.FindCollectionByNameOrId("ai_questions")
	if err != nil {
		return err
	}
	collection.Fields.RemoveByName("internet_search")
	collection.Fields.RemoveByName("references")
	return txApp.Save(collection)
}
