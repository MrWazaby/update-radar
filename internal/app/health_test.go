package app

import (
	"testing"
	"time"

	"github.com/MrWazaby/update-radar/internal/sources"
)

func TestDeriveSourceHealth(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	healthy := sources.Health{Name: "github", State: "healthy", LastSuccess: now.Add(-3 * time.Hour)}
	if got := deriveSourceHealth(healthy, false, time.Hour, true, now); got.State != "stale" {
		t.Fatalf("old healthy source state = %q, want stale", got.State)
	}
	failed := healthy
	failed.State = "failed"
	if got := deriveSourceHealth(failed, false, time.Hour, true, now); got.State != "failed" {
		t.Fatalf("failed source state = %q, want failed", got.State)
	}
	if got := deriveSourceHealth(healthy, true, time.Hour, true, now); got.State != "disabled" {
		t.Fatalf("disabled scheduler state = %q, want disabled", got.State)
	}
	if got := deriveSourceHealth(healthy, false, time.Hour, false, now); got.State != "not_configured" {
		t.Fatalf("unconfigured source state = %q, want not_configured", got.State)
	}
	healthy.LastSuccess = now.Add(-time.Minute)
	if got := deriveSourceHealth(healthy, false, time.Hour, true, now); got.State != "healthy" {
		t.Fatalf("recent source state = %q, want healthy", got.State)
	}
}

func TestLoadSourceHealthPreservesLatestPersistedState(t *testing.T) {
	environment := newTestEnvironment(t, func(config *Config) {
		config.DisableScheduler = false
		config.GitHubInterval = time.Hour
		config.NVDInterval = time.Hour
		config.DebianInterval = time.Hour
		config.DigestInterval = time.Hour
	})
	if err := environment.server.saveSourceState(environment.server.App, "github", "", "healthy", "", nil); err != nil {
		t.Fatal(err)
	}
	health := environment.server.loadSourceHealth()
	byName := map[string]sources.Health{}
	for _, item := range health {
		byName[item.Name] = item
	}
	if got := byName["github"].State; got != "healthy" {
		t.Fatalf("persisted GitHub state = %q, want healthy", got)
	}
	if got := byName["digest"].State; got != "not_configured" {
		t.Fatalf("digest state without channels = %q, want not_configured", got)
	}
	environment.server.Scheduler.SetPaused(true)
	for _, item := range environment.server.loadSourceHealth() {
		if item.State != "disabled" {
			t.Fatalf("paused source %s state = %q, want disabled", item.Name, item.State)
		}
	}
}
