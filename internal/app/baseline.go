package app

import (
	"strings"

	"github.com/MrWazaby/update-radar/internal/version"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func baselineAllows(baseline, targetVersion, ecosystem string) bool {
	baseline = strings.TrimSpace(baseline)
	targetVersion = strings.TrimSpace(targetVersion)
	if baseline == "" || targetVersion == "" {
		return true
	}
	comparison, err := version.Compare(targetVersion, baseline, version.Ecosystem(ecosystem))
	if err != nil {
		return true
	}
	return comparison > 0
}

func baselineAllowsUpdate(baseline, kind, targetVersion, ecosystem string) bool {
	if kind != "release" && kind != "security" {
		return true
	}
	baseline = strings.TrimSpace(baseline)
	targetVersion = strings.TrimSpace(targetVersion)
	if baseline == "" {
		return true
	}
	if targetVersion == "" {
		// When a baseline is set, hide security updates with no fix version.
		// These come from Debian findings with fixed_version "0" (no fix
		// recorded) across every release in the tracker, and cannot be
		// compared against the baseline. Releases always carry a version.
		return kind == "release"
	}
	comparison, err := version.Compare(targetVersion, baseline, version.Ecosystem(ecosystem))
	if err != nil {
		return true
	}
	return comparison > 0
}

func latestReleaseVersion(txApp core.App, product *core.Record) string {
	releases, err := txApp.FindRecordsByFilter("releases", "product = {:product}", "", 500, 0, dbx.Params{"product": product.Id})
	if err != nil {
		return ""
	}
	ecosystem := version.Ecosystem(product.GetString("ecosystem"))
	newer := func(candidate, current string) bool {
		result, err := version.IsNewer(candidate, current, ecosystem)
		return err == nil && result
	}
	best := ""
	fallback := ""
	for _, release := range releases {
		if release.GetBool("draft") {
			continue
		}
		candidate := strings.TrimSpace(release.GetString("normalized_version"))
		if candidate == "" {
			continue
		}
		if fallback == "" || newer(candidate, fallback) {
			fallback = candidate
		}
		if release.GetBool("prerelease") {
			continue
		}
		if best == "" || newer(candidate, best) {
			best = candidate
		}
	}
	if best != "" {
		return best
	}
	return fallback
}
