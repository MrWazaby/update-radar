package app

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/MrWazaby/update-radar/internal/version"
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

func versionNewer(candidate, current, ecosystem string) bool {
	result, err := version.IsNewer(candidate, current, version.Ecosystem(ecosystem))
	if err != nil {
		return candidate > current
	}
	return result
}

func (s *Server) handleBulkBump(e *core.RequestEvent) error {
	var body struct {
		UpdateIDs []string `json:"update_ids"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid bulk bump request.", nil)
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
	type productBump struct {
		product *core.Record
		version string
	}
	byProduct := map[string]*productBump{}
	results := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		record, err := s.App.FindRecordById("updates", id)
		if err != nil || record == nil || !access.productIDs[record.GetString("product")] {
			results = append(results, map[string]any{"id": id, "status": "error", "message": "Update not found."})
			continue
		}
		product := access.products[record.GetString("product")]
		group := byProduct[product.Id]
		if group == nil {
			group = &productBump{product: product}
			byProduct[product.Id] = group
		}
		target := strings.TrimSpace(record.GetString("target_version"))
		if target != "" && (group.version == "" || versionNewer(target, group.version, product.GetString("ecosystem"))) {
			group.version = target
		}
	}
	productIDs := make([]string, 0, len(byProduct))
	for productID := range byProduct {
		productIDs = append(productIDs, productID)
	}
	sort.Slice(productIDs, func(i, j int) bool {
		left, right := byProduct[productIDs[i]].product, byProduct[productIDs[j]].product
		if left.GetString("name") != right.GetString("name") {
			return left.GetString("name") < right.GetString("name")
		}
		return left.Id < right.Id
	})
	updated := 0
	for _, productID := range productIDs {
		group := byProduct[productID]
		name := group.product.GetString("name")
		if group.version == "" {
			results = append(results, map[string]any{"product_id": productID, "product_name": name, "status": "error", "message": "No target version to bump to."})
			continue
		}
		subscription, err := subscriptionFor(s.App, e.Auth.Id, productID)
		if err != nil {
			results = append(results, map[string]any{"product_id": productID, "product_name": name, "status": "error", "message": "Subscription not found."})
			continue
		}
		resolved := 0
		err = s.App.RunInTransaction(func(txApp core.App) error {
			var bumpErr error
			resolved, bumpErr = bumpProductVersion(txApp, e.Auth.Id, group.product, subscription, group.version)
			return bumpErr
		})
		var decision *decisionError
		switch {
		case errors.As(err, &decision):
			results = append(results, map[string]any{"product_id": productID, "product_name": name, "status": "error", "message": decision.message})
		case err != nil:
			results = append(results, map[string]any{"product_id": productID, "product_name": name, "status": "error", "message": "The version bump could not be saved."})
		default:
			updated++
			results = append(results, map[string]any{"product_id": productID, "product_name": name, "version": group.version, "status": "ok", "resolved": resolved})
		}
	}
	return e.JSON(http.StatusOK, map[string]any{"results": results, "updated": updated})
}
