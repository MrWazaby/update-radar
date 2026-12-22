package app

import (
	"context"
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
		sources := []struct {
			name string
			run  func(context.Context, string) error
		}{
			{"github", s.ingestGitHub},
			{"nvd", s.ingestNVD},
			{"debian", s.ingestDebian},
		}
		type sourceOutcome struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			Message string `json:"message,omitempty"`
		}
		outcomes := make([]sourceOutcome, 0, len(sources))
		var errs []error
		succeeded := 0
		for _, source := range sources {
			if err := source.run(e.Request.Context(), productID); err != nil {
				outcomes = append(outcomes, sourceOutcome{Name: source.name, Status: "failed", Message: notify.SafeError(err.Error())})
				errs = append(errs, err)
				continue
			}
			outcomes = append(outcomes, sourceOutcome{Name: source.name, Status: "healthy"})
			succeeded++
		}
		status := "healthy"
		message := "Manual check completed."
		switch {
		case succeeded == 0:
			status = "failed"
			message = notify.SafeError(errors.Join(errs...).Error())
		case succeeded < len(sources):
			message = "Manual check finished with source errors; last known good source data is retained."
		}
		if err := s.saveSourceState(s.App, "manual", productID, status, message, nil); err != nil {
			return s.internalError(e, err)
		}
		results = append(results, map[string]any{"product_id": productID, "status": status, "message": message, "sources": outcomes})
	}
	return e.JSON(http.StatusOK, map[string]any{"results": results})
}
