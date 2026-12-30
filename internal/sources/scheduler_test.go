package sources

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSchedulerRecordsSuccessWithoutNewItems(t *testing.T) {
	calls := 0
	scheduler := NewScheduler([]Job{{Name: "github", Run: func(context.Context) error {
		calls++
		return nil
	}}})
	if err := scheduler.RunNow(context.Background(), "github"); err != nil {
		t.Fatal(err)
	}
	health := scheduler.Health()[0]
	if calls != 1 || health.State != "healthy" || health.LastSuccess.IsZero() || health.LastAttempt.IsZero() {
		t.Fatalf("unexpected health: %#v", health)
	}
}

func TestSchedulerFailureRetainsLastSuccess(t *testing.T) {
	calls := 0
	scheduler := NewScheduler([]Job{{Name: "debian", MaxAttempts: 2, Run: func(context.Context) error {
		calls++
		if calls == 1 {
			return nil
		}
		return errors.New("mock failure")
	}}})
	_ = scheduler.RunNow(context.Background(), "debian")
	first := scheduler.Health()[0].LastSuccess
	if err := scheduler.RunNow(context.Background(), "debian"); err == nil {
		t.Fatal("expected failure")
	}
	health := scheduler.Health()[0]
	if health.State != "failed" || !health.LastSuccess.Equal(first) || calls != 3 {
		t.Fatalf("unexpected health: %#v, calls %d", health, calls)
	}
}

func TestSchedulerHonorsPause(t *testing.T) {
	scheduler := NewScheduler([]Job{{Name: "debian", Interval: time.Hour, Run: func(context.Context) error { return nil }}})
	scheduler.SetPaused(true)
	if !scheduler.Paused() {
		t.Fatal("scheduler did not pause")
	}
}
