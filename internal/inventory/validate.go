package inventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	SchemaVersion = "update-radar-inventory/v1"
	ScriptVersion = "1.0.0"
	MaxFileSize   = 2 << 20
	MaxPackages   = 5000
)

type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Manager string `json:"manager"`
}

type Report struct {
	SchemaVersion string    `json:"schema_version"`
	ReportID      string    `json:"report_id"`
	GeneratedAt   string    `json:"generated_at"`
	Hostname      string    `json:"hostname"`
	OS            string    `json:"os"`
	Architecture  string    `json:"architecture"`
	ScriptVersion string    `json:"script_version"`
	Packages      []Package `json:"packages"`
	GeneratedTime time.Time `json:"-"`
	ContentHash   string    `json:"-"`
	OriginalName  string    `json:"-"`
}

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

func Parse(reader io.Reader) (*Report, error) {
	limited := io.LimitReader(reader, MaxFileSize+1)
	content, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read inventory: %w", err)
	}
	if len(content) > MaxFileSize {
		return nil, &ValidationError{Field: "file", Message: "exceeds the 2 MiB limit"}
	}
	if len(content) == 0 {
		return nil, &ValidationError{Field: "file", Message: "is empty"}
	}
	if !utf8.Valid(content) {
		return nil, &ValidationError{Field: "file", Message: "is not valid UTF-8"}
	}
	if bytes.Contains(content, []byte{0}) {
		return nil, &ValidationError{Field: "file", Message: "contains a null byte"}
	}

	var report Report
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return nil, &ValidationError{Field: "json", Message: "does not match update-radar-inventory/v1"}
	}
	if err := ensureJSONEnd(decoder); err != nil {
		return nil, err
	}
	if err := report.Validate(); err != nil {
		return nil, err
	}
	hash := sha256.Sum256(content)
	report.ContentHash = hex.EncodeToString(hash[:])
	return &report, nil
}

func ensureJSONEnd(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return &ValidationError{Field: "json", Message: "contains multiple JSON values"}
	}
	return nil
}

func (r *Report) Validate() error {
	if r.SchemaVersion != SchemaVersion {
		return &ValidationError{Field: "schema_version", Message: "must be update-radar-inventory/v1"}
	}
	if err := validString("report_id", r.ReportID, 1, 128); err != nil {
		return err
	}
	if err := validString("hostname", r.Hostname, 1, 253); err != nil {
		return err
	}
	if err := validString("os", r.OS, 1, 128); err != nil {
		return err
	}
	if err := validString("architecture", r.Architecture, 1, 64); err != nil {
		return err
	}
	if err := validString("script_version", r.ScriptVersion, 1, 64); err != nil {
		return err
	}
	generated, err := time.Parse(time.RFC3339, r.GeneratedAt)
	if err != nil || generated.IsZero() {
		return &ValidationError{Field: "generated_at", Message: "must be an RFC 3339 timestamp"}
	}
	r.GeneratedTime = generated.UTC()
	if r.Packages == nil {
		return &ValidationError{Field: "packages", Message: "must be an array"}
	}
	if len(r.Packages) > MaxPackages {
		return &ValidationError{Field: "packages", Message: fmt.Sprintf("exceeds the %d package limit", MaxPackages)}
	}
	seen := make(map[string]struct{}, len(r.Packages))
	for index, item := range r.Packages {
		field := fmt.Sprintf("packages[%d]", index)
		if err := validString(field+".name", item.Name, 1, 255); err != nil {
			return err
		}
		if err := validString(field+".version", item.Version, 1, 255); err != nil {
			return err
		}
		item.Manager = strings.ToLower(strings.TrimSpace(item.Manager))
		switch item.Manager {
		case "dpkg", "rpm", "pacman", "snap", "flatpak":
		default:
			return &ValidationError{Field: field + ".manager", Message: "is not a supported package manager"}
		}
		key := item.Manager + "\x00" + item.Name + "\x00" + item.Version
		if _, exists := seen[key]; exists {
			return &ValidationError{Field: field, Message: "duplicates an earlier package entry"}
		}
		seen[key] = struct{}{}
		r.Packages[index] = item
	}
	return nil
}

func validString(field, value string, minimum, maximum int) error {
	value = strings.TrimSpace(value)
	if len(value) < minimum || len(value) > maximum || utf8.RuneCountInString(value) > maximum {
		return &ValidationError{Field: field, Message: fmt.Sprintf("must contain %d to %d characters", minimum, maximum)}
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return &ValidationError{Field: field, Message: "contains control characters"}
		}
	}
	return nil
}
