package updates

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MrWazaby/update-radar/internal/version"
)

type Status string

const (
	ToCheck    Status = "to_check"
	InProgress Status = "in_progress"
	Done       Status = "done"
	WontDo     Status = "wont_do"
)

func ValidStatus(value string) bool {
	switch Status(value) {
	case ToCheck, InProgress, Done, WontDo:
		return true
	default:
		return false
	}
}

func ValidateTransition(current, next, note string) (string, error) {
	if !ValidStatus(next) {
		return "", errors.New("status must be to_check, in_progress, done, or wont_do")
	}
	if current != "" && !ValidStatus(current) {
		return "", errors.New("current status is invalid")
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return "", errors.New("note exceeds 2000 bytes")
	}
	if Status(next) == WontDo && note == "" {
		return "", errors.New("a note is required when selecting Won't do")
	}
	return note, nil
}

func DedupeKey(productID, kind, targetVersion, source, sourceID, confidence string) (string, error) {
	if strings.TrimSpace(productID) == "" || strings.TrimSpace(source) == "" || strings.TrimSpace(sourceID) == "" {
		return "", errors.New("product, source, and source ID are required for deduplication")
	}
	kind = strings.TrimSpace(kind)
	targetVersion = strings.TrimSpace(targetVersion)
	if kind == "security" && confidence == "high" && targetVersion != "" {
		return productID + ":security:" + targetVersion, nil
	}
	return fmt.Sprintf("%s:%s:%s:%s", productID, kind, source, sourceID), nil
}

func MergeSeverity(current, candidate string) string {
	if severityRank(candidate) > severityRank(current) {
		return candidate
	}
	if current == "" {
		return "unknown"
	}
	return current
}

func severityRank(severity string) int {
	switch severity {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func Applicable(installed, affectedRange, fixedVersion, ecosystem string) (bool, error) {
	return version.IsAffected(installed, affectedRange, fixedVersion, version.Ecosystem(ecosystem))
}
