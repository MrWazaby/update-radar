package analysis

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

const PromptVersion = "update-radar-assessment/v1"

type Assessment struct {
	Urgency           string   `json:"urgency"`
	Confidence        string   `json:"confidence"`
	Rationale         string   `json:"rationale"`
	RecommendedAction string   `json:"recommended_action"`
	EvidenceRefs      []string `json:"evidence_refs"`
}

type Input struct {
	Product         string           `json:"product"`
	PreviousVersion string           `json:"previous_version,omitempty"`
	TargetVersion   string           `json:"target_version,omitempty"`
	ReleaseNotes    string           `json:"release_notes,omitempty"`
	CVEs            []CVEEvidence    `json:"cves,omitempty"`
	Debian          []DebianEvidence `json:"debian,omitempty"`
}

type CVEEvidence struct {
	ID         string  `json:"id"`
	Summary    string  `json:"summary"`
	CVSSScore  float64 `json:"cvss_score,omitempty"`
	CVSSVector string  `json:"cvss_vector,omitempty"`
	Severity   string  `json:"severity"`
	SourceURL  string  `json:"source_url"`
}

type DebianEvidence struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	FixedVersion string `json:"fixed_version"`
	Urgency      string `json:"urgency"`
	SourceURL    string `json:"source_url"`
}

func (i Input) Hash(model string) string {
	canonical, _ := json.Marshal(struct {
		Input         Input  `json:"input"`
		Model         string `json:"model"`
		PromptVersion string `json:"prompt_version"`
	}{i, model, PromptVersion})
	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:])
}

func ParseAssessment(reader io.Reader) (*Assessment, error) {
	decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
	decoder.DisallowUnknownFields()
	var assessment Assessment
	if err := decoder.Decode(&assessment); err != nil {
		return nil, fmt.Errorf("invalid assessment JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("assessment contains multiple JSON values")
	}
	if err := assessment.Validate(); err != nil {
		return nil, err
	}
	return &assessment, nil
}

func (a *Assessment) Validate() error {
	if !allowed(a.Urgency, "low", "medium", "high", "critical") {
		return errors.New("urgency must be low, medium, high, or critical")
	}
	if !allowed(a.Confidence, "low", "medium", "high") {
		return errors.New("confidence must be low, medium, or high")
	}
	if err := bounded("rationale", a.Rationale, 1, 2000); err != nil {
		return err
	}
	if err := bounded("recommended_action", a.RecommendedAction, 1, 1000); err != nil {
		return err
	}
	if len(a.EvidenceRefs) > 20 {
		return errors.New("evidence_refs exceeds 20 entries")
	}
	for _, reference := range a.EvidenceRefs {
		if err := bounded("evidence_refs", reference, 1, 1000); err != nil {
			return err
		}
		if strings.Contains(reference, "://") {
			parsed, err := url.Parse(reference)
			if err != nil || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" {
				return errors.New("evidence_refs contains an invalid source URL")
			}
		}
	}
	return nil
}

func allowed(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func bounded(field, value string, minimum, maximum int) error {
	value = strings.TrimSpace(value)
	if len(value) < minimum || len(value) > maximum {
		return fmt.Errorf("%s must contain %d to %d bytes", field, minimum, maximum)
	}
	return nil
}

func Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"urgency":            map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "critical"}},
			"confidence":         map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}},
			"rationale":          map[string]any{"type": "string", "maxLength": 2000},
			"recommended_action": map[string]any{"type": "string", "maxLength": 1000},
			"evidence_refs":      map[string]any{"type": "array", "items": map[string]any{"type": "string", "maxLength": 1000}, "maxItems": 20},
		},
		"required":             []string{"urgency", "confidence", "rationale", "recommended_action", "evidence_refs"},
		"additionalProperties": false,
	}
}

func CanonicalAssessment(value *Assessment) string {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	return strings.TrimSpace(output.String())
}
