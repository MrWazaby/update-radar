package app

import (
	"encoding/json"
	"sort"

	"github.com/pocketbase/pocketbase/core"
)

type Evidence struct {
	Kind          string            `json:"kind"`
	Source        string            `json:"source"`
	SourceID      string            `json:"source_id"`
	Title         string            `json:"title,omitempty"`
	URL           string            `json:"url,omitempty"`
	Confidence    string            `json:"confidence"`
	Summary       string            `json:"summary,omitempty"`
	AffectedRange string            `json:"affected_range,omitempty"`
	FixedVersion  string            `json:"fixed_version,omitempty"`
	Release       string            `json:"release,omitempty"`
	Status        string            `json:"status,omitempty"`
	Urgency       string            `json:"urgency,omitempty"`
	Repositories  map[string]string `json:"repositories,omitempty"`
	SourceTime    string            `json:"source_time,omitempty"`
	PayloadHash   string            `json:"payload_hash,omitempty"`
}

func evidenceFromRecord(record *core.Record) []Evidence {
	raw := exportedField(record, "evidence")
	if raw == nil {
		return []Evidence{}
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return []Evidence{}
	}
	var result []Evidence
	if json.Unmarshal(encoded, &result) != nil {
		return []Evidence{}
	}
	return result
}

func mergeEvidence(groups ...[]Evidence) []Evidence {
	byKey := map[string]Evidence{}
	for _, group := range groups {
		for _, item := range group {
			key := item.Source + "\x00" + item.SourceID + "\x00" + item.Release + "\x00" + item.FixedVersion
			if existing, found := byKey[key]; found {
				if confidenceRank(item.Confidence) > confidenceRank(existing.Confidence) {
					item.Summary = existing.Summary
					byKey[key] = item
				}
				continue
			}
			byKey[key] = item
		}
	}
	result := make([]Evidence, 0, len(byKey))
	for _, item := range byKey {
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Source == result[j].Source {
			return result[i].SourceID < result[j].SourceID
		}
		return result[i].Source < result[j].Source
	})
	return result
}

func confidenceRank(value string) int {
	switch value {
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
