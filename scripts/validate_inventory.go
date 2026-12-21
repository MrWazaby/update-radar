package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	content, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	var report struct {
		SchemaVersion string `json:"schema_version"`
		ReportID      string `json:"report_id"`
		GeneratedAt   string `json:"generated_at"`
		Hostname      string `json:"hostname"`
		OS            string `json:"os"`
		Architecture  string `json:"architecture"`
		ScriptVersion string `json:"script_version"`
		Packages      []struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Manager string `json:"manager"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(content, &report); err != nil {
		panic(err)
	}
	if report.SchemaVersion != "update-radar-inventory/v1" || report.ReportID == "" || report.Hostname == "" || report.OS == "" || report.Architecture == "" || report.ScriptVersion != "1.0.0" || len(report.Packages) != 6 {
		panic("invalid inventory metadata or package count")
	}
	if _, err := time.Parse(time.RFC3339, report.GeneratedAt); err != nil {
		panic(err)
	}
	managers := map[string]bool{}
	for _, item := range report.Packages {
		if item.Name == "" || item.Version == "" {
			panic("invalid package")
		}
		managers[item.Manager] = true
	}
	for _, manager := range []string{"dpkg", "rpm", "pacman", "snap", "flatpak"} {
		if !managers[manager] {
			panic(fmt.Sprintf("missing manager %s", manager))
		}
	}
}
