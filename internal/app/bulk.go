package app

import (
	"errors"
	"net/http"
	"strings"

	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleBulkUpdateState(e *core.RequestEvent) error {
	var body struct {
		UpdateIDs []string `json:"update_ids"`
		Status    string   `json:"status"`
		Note      string   `json:"note"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid bulk decision.", nil)
	}
	if !updates.ValidStatus(body.Status) {
		return e.BadRequestError("Status must be to_check, in_progress, done, or wont_do.", nil)
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(body.UpdateIDs))
	for _, id := range body.UpdateIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return e.BadRequestError("Select at least one update.", nil)
	}
	if len(ids) > 100 {
		return e.BadRequestError("Bulk decisions are limited to 100 updates.", nil)
	}
	access, err := loadUserAccess(s.App, e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	results := make([]map[string]any, 0, len(ids))
	updated := 0
	for _, id := range ids {
		record, err := s.App.FindRecordById("updates", id)
		if err != nil || record == nil || !access.productIDs[record.GetString("product")] {
			results = append(results, map[string]any{"id": id, "status": "error", "message": "Update not found."})
			continue
		}
		err = s.App.RunInTransaction(func(txApp core.App) error {
			_, err := applyUpdateState(txApp, e.Auth.Id, record, body.Status, body.Note)
			return err
		})
		var decision *decisionError
		switch {
		case errors.As(err, &decision):
			results = append(results, map[string]any{"id": id, "status": "error", "message": decision.message})
		case err != nil:
			results = append(results, map[string]any{"id": id, "status": "error", "message": "The decision could not be saved."})
		default:
			updated++
			results = append(results, map[string]any{"id": id, "status": "ok"})
		}
	}
	return e.JSON(http.StatusOK, map[string]any{"results": results, "updated": updated})
}
