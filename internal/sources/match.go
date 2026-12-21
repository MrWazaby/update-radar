package sources

import (
	"encoding/json"
	"strings"
)

type ProductMatchData struct {
	ID                  string
	Name                string
	Vendor              string
	CPE                 string
	PURL                string
	DebianSourcePackage string
	Metadata            map[string]any
}

func MatchVulnerability(product ProductMatchData, vulnerability Vulnerability, keywordOnly bool) (string, bool) {
	confidence, matched, _, _ := MatchVulnerabilityDetails(product, vulnerability, keywordOnly)
	return confidence, matched
}

func MatchVulnerabilityDetails(product ProductMatchData, vulnerability Vulnerability, keywordOnly bool) (string, bool, string, string) {
	if explicitCVEMapping(product.Metadata, vulnerability.CVEID) {
		return "high", true, "", ""
	}
	criteria := matchingCriteria(product, vulnerability.Configurations)
	if criteria != nil {
		affectedRange, fixedVersion := rangeFromCriteria(criteria)
		return "high", true, affectedRange, fixedVersion
	}
	if keywordOnly {
		return "low", true, "", ""
	}
	return "unmatched", false, "", ""
}

func explicitCVEMapping(metadata map[string]any, cveID string) bool {
	value, exists := metadata["cve_ids"]
	if !exists {
		return false
	}
	switch identifiers := value.(type) {
	case []string:
		for _, identifier := range identifiers {
			if strings.EqualFold(identifier, cveID) {
				return true
			}
		}
	case []any:
		for _, identifier := range identifiers {
			if text, ok := identifier.(string); ok && strings.EqualFold(text, cveID) {
				return true
			}
		}
	}
	return false
}

func matchingCriteria(product ProductMatchData, raw json.RawMessage) map[string]any {
	if len(raw) == 0 || product.Name == "" {
		return nil
	}
	var configurations any
	if json.Unmarshal(raw, &configurations) != nil {
		return nil
	}
	var matched map[string]any
	walkConfigurations(configurations, func(criteria map[string]any) bool {
		cpe := stringValue(criteria["cpe23Uri"])
		if cpe == "" {
			cpe = stringValue(criteria["cpeName"])
		}
		purl := stringValue(criteria["purl"])
		if cpe != "" && cpeProductMatches(product, cpe) || product.PURL != "" && purl != "" && strings.EqualFold(purl, product.PURL) {
			matched = criteria
			return true
		}
		return false
	})
	return matched
}

func rangeFromCriteria(criteria map[string]any) (string, string) {
	if criteria == nil {
		return "", ""
	}
	constraints := make([]string, 0, 4)
	fixedVersion := ""
	for _, item := range []struct {
		key      string
		operator string
		fixed    bool
	}{
		{"versionStartIncluding", ">=", false},
		{"versionStartExcluding", ">", false},
		{"versionEndIncluding", "<=", false},
		{"versionEndExcluding", "<", true},
	} {
		value := stringValue(criteria[item.key])
		if value == "" || value == "*" || value == "-" {
			continue
		}
		constraints = append(constraints, item.operator+" "+value)
		if item.fixed {
			fixedVersion = value
		}
	}
	return strings.Join(constraints, ", "), fixedVersion
}

func walkConfigurations(value any, visit func(map[string]any) bool) bool {
	switch typed := value.(type) {
	case map[string]any:
		if criteria, ok := typed["criteria"].(map[string]any); ok && visit(criteria) {
			return true
		}
		if criteria, ok := typed["criteria"].(string); ok {
			enriched := map[string]any{"cpe23Uri": criteria}
			for key, child := range typed {
				enriched[key] = child
			}
			if visit(enriched) {
				return true
			}
		}
		if cpe := stringValue(typed["cpe23Uri"]); cpe != "" && visit(typed) {
			return true
		}
		for _, child := range typed {
			if walkConfigurations(child, visit) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if walkConfigurations(child, visit) {
				return true
			}
		}
	}
	return false
}

func cpeProductMatches(product ProductMatchData, cpe string) bool {
	if product.CPE != "" && strings.EqualFold(cpe, product.CPE) {
		return true
	}
	parts := strings.Split(cpe, ":")
	if len(parts) < 6 || parts[0] != "cpe" || parts[1] != "2.3" {
		return false
	}
	vendor := normalizeMatch(parts[3])
	productName := normalizeMatch(parts[4])
	if productName == normalizeMatch(product.Name) && (product.Vendor == "" || vendor == normalizeMatch(product.Vendor)) {
		return true
	}
	productCPEParts := strings.Split(product.CPE, ":")
	return len(productCPEParts) >= 6 && productName == normalizeMatch(productCPEParts[4]) && vendor == normalizeMatch(productCPEParts[3])
}

func normalizeMatch(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "\\_", "_")
	value = strings.ReplaceAll(value, "\\-", "-")
	return strings.Join(strings.Fields(value), "_")
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}
