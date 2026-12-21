package inventory

import "strings"

type Product struct {
	ID                  string
	Name                string
	PackageNames        []string
	DebianSourcePackage string
}

type Match struct {
	Package     Package
	ProductID   string
	ProductName string
	Confidence  string
}

func MatchPackages(report *Report, products []Product) []Match {
	matches := make([]Match, 0, len(report.Packages))
	for _, item := range report.Packages {
		match := Match{Package: item, Confidence: "unmatched"}
		bestRank := 0
		for _, product := range products {
			confidence := matchConfidence(item.Name, product)
			rank := confidenceRank(confidence)
			if rank > bestRank {
				match.ProductID = product.ID
				match.ProductName = product.Name
				match.Confidence = confidence
				bestRank = rank
			}
		}
		matches = append(matches, match)
	}
	return matches
}

func matchConfidence(packageName string, product Product) string {
	normalized := normalizePackage(packageName)
	for _, candidate := range product.PackageNames {
		if normalized != "" && normalized == normalizePackage(candidate) {
			return "high"
		}
	}
	if product.DebianSourcePackage != "" && normalized == normalizePackage(product.DebianSourcePackage) {
		return "medium"
	}
	return "unmatched"
}

func normalizePackage(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimSuffix(value, ":amd64")
	value = strings.TrimSuffix(value, ":arm64")
	value = strings.TrimSuffix(value, ":i386")
	return value
}

func confidenceRank(confidence string) int {
	switch confidence {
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

func Summarize(matches []Match) map[string]int {
	summary := map[string]int{"high": 0, "medium": 0, "low": 0, "unmatched": 0}
	for _, match := range matches {
		summary[match.Confidence]++
	}
	return summary
}
