package app

import (
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleProductReview(e *core.RequestEvent) error {
	product, err := accessibleProduct(s.App, e.Request.PathValue("id"), e.Auth.Id)
	if err != nil {
		return e.NotFoundError("Product not found.", nil)
	}
	mappings, err := s.App.FindRecordsByFilter("product_vulnerabilities", "product = {:product} && matching_confidence = 'low'", "-created", 200, 0, dbx.Params{"product": product.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	result := make([]map[string]any, 0, len(mappings))
	for _, mapping := range mappings {
		vulnerability, err := s.App.FindRecordById("vulnerabilities", mapping.GetString("vulnerability"))
		if err != nil {
			continue
		}
		item := vulnerabilityDTO(vulnerability)
		item["mapping_id"] = mapping.Id
		item["affected_range"] = mapping.GetString("affected_range")
		item["fixed_version"] = mapping.GetString("fixed_version")
		item["matching_confidence"] = mapping.GetString("matching_confidence")
		item["source_reference"] = mapping.GetString("source_reference")
		result = append(result, item)
	}
	return e.JSON(http.StatusOK, map[string]any{"product": map[string]any{"id": product.Id, "name": product.GetString("name")}, "reviews": result, "confirmed": false})
}
