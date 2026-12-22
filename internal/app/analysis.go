package app

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/MrWazaby/update-radar/internal/analysis"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleAnalyze(e *core.RequestEvent) error {
	update, access, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || update == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	product := access.products[update.GetString("product")]
	subscription, err := subscriptionFor(s.App, e.Auth.Id, product.Id)
	if err != nil || !subscription.GetBool("enabled") || !subscription.GetBool("mistral_analysis") {
		return e.ForbiddenError("Enable Mistral analysis for this product subscription before requesting an assessment.", nil)
	}
	input := s.analysisInput(update, product)
	inputHash := input.Hash(s.Config.MistralModel)
	cached, err := s.App.FindFirstRecordByFilter("ai_assessments", "update = {:update} && model = {:model} && prompt_version = {:prompt} && input_hash = {:hash}", dbx.Params{"update": update.Id, "model": s.Config.MistralModel, "prompt": analysis.PromptVersion, "hash": inputHash})
	if err == nil {
		return e.JSON(http.StatusOK, map[string]any{"assessment": assessmentDTO(cached), "cached": true})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return s.internalError(e, err)
	}
	assessment, err := s.Mistral.Assess(e.Request.Context(), input)
	if err != nil {
		return e.JSON(http.StatusServiceUnavailable, map[string]any{
			"message": "Mistral analysis is unavailable. Deterministic evidence is still available.",
			"data":    map[string]any{"code": "analysis_unavailable"},
			"status":  http.StatusServiceUnavailable,
		})
	}
	record := core.NewRecord(mustCollection(s.App, "ai_assessments"))
	record.Set("update", update.Id)
	record.Set("model", s.Config.MistralModel)
	record.Set("prompt_version", analysis.PromptVersion)
	record.Set("input_hash", inputHash)
	record.Set("urgency", assessment.Urgency)
	record.Set("confidence", assessment.Confidence)
	record.Set("rationale", assessment.Rationale)
	record.Set("recommended_action", assessment.RecommendedAction)
	record.Set("evidence_refs", assessment.EvidenceRefs)
	record.Set("timestamp", mustDateTime(time.Now().UTC()))
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusCreated, map[string]any{"assessment": assessmentDTO(record), "cached": false})
}

func (s *Server) analysisInput(update, product *core.Record) analysis.Input {
	input := analysis.Input{
		Product: product.GetString("name"), PreviousVersion: update.GetString("previous_version"), TargetVersion: update.GetString("target_version"),
		CVEs: []analysis.CVEEvidence{}, Debian: []analysis.DebianEvidence{},
	}
	if releaseID := update.GetString("related_release"); releaseID != "" {
		if release, err := s.App.FindRecordById("releases", releaseID); err == nil {
			input.ReleaseNotes = truncateText(release.GetString("notes"), 8000)
		}
	}
	links, err := s.App.FindRecordsByFilter("update_vulnerabilities", "update = {:update}", "", 20, 0, dbx.Params{"update": update.Id})
	if err == nil {
		for _, link := range links {
			vulnerability, err := s.App.FindRecordById("vulnerabilities", link.GetString("vulnerability"))
			if err != nil {
				continue
			}
			input.CVEs = append(input.CVEs, analysis.CVEEvidence{
				ID: vulnerability.GetString("cve_id"), Summary: truncateText(vulnerability.GetString("summary"), 2000),
				CVSSScore: vulnerability.GetFloat("cvss_score"), CVSSVector: vulnerability.GetString("cvss_vector"),
				Severity: vulnerability.GetString("severity"), SourceURL: vulnerability.GetString("source_url"),
			})
		}
	}
	findings, err := s.App.FindRecordsByFilter("debian_findings", "update = {:update}", "", 20, 0, dbx.Params{"update": update.Id})
	if err == nil {
		for _, finding := range findings {
			input.Debian = append(input.Debian, analysis.DebianEvidence{
				ID: finding.GetString("finding_id"), Status: finding.GetString("status"), FixedVersion: finding.GetString("fixed_version"),
				Urgency: finding.GetString("urgency"), SourceURL: finding.GetString("tracker_url"),
			})
		}
	}
	return input
}

func truncateText(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	if maximum <= 0 {
		return ""
	}
	for maximum > 0 && !utf8.RuneStart(value[maximum]) {
		maximum--
	}
	return value[:maximum]
}
