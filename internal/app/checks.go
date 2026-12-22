package app

import (
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleManualChecks(e *core.RequestEvent) error {
	var body struct {
		ProductID string `json:"product_id"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid manual check request.", nil)
	}
	access, err := loadUserAccess(s.App, e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	productIDs := make([]string, 0, len(access.productIDs))
	if body.ProductID != "" {
		if !access.productIDs[body.ProductID] {
			return e.NotFoundError("Product not found in your subscriptions or imported inventory.", nil)
		}
		productIDs = append(productIDs, body.ProductID)
	} else {
		for productID := range access.productIDs {
			productIDs = append(productIDs, productID)
		}
		sort.Strings(productIDs)
	}
	results := make([]map[string]any, 0, len(productIDs))
	for _, productID := range productIDs {
		cooldown, err := s.App.FindFirstRecordByFilter("source_states", "source = 'manual' && product_scope = {:scope}", dbx.Params{"scope": productID})
		if err == nil && time.Since(cooldown.GetDateTime("last_attempt").Time()) < 5*time.Minute {
			results = append(results, map[string]any{"product_id": productID, "status": "cooldown", "message": "Wait five minutes between manual checks for this product."})
			continue
		}
		if err := s.saveSourceState(s.App, "manual", productID, "running", "", nil); err != nil {
			return s.internalError(e, err)
		}
		checkErr := errors.Join(
			s.ingestGitHub(e.Request.Context(), productID),
			s.ingestNVD(e.Request.Context(), productID),
			s.ingestDebian(e.Request.Context(), productID),
		)
		status := "healthy"
		message := "Manual check completed."
		if checkErr != nil {
			status = "failed"
			message = notify.SafeError(checkErr.Error())
		}
		if err := s.saveSourceState(s.App, "manual", productID, status, message, nil); err != nil {
			return s.internalError(e, err)
		}
		results = append(results, map[string]any{"product_id": productID, "status": status, "message": message})
	}
	return e.JSON(http.StatusOK, map[string]any{"results": results})
}
