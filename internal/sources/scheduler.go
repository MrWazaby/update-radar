package sources

import (
	"context"
	"errors"
	"math/rand/v2"
	"sort"
	"sync"
	"time"
)

type Job struct {
	Name        string
	Interval    time.Duration
	Jitter      time.Duration
	MaxAttempts int
	Run         func(context.Context) error
}

type Health struct {
	Name        string    `json:"name"`
	LastSuccess time.Time `json:"last_success,omitempty"`
	LastAttempt time.Time `json:"last_attempt,omitempty"`
	NextRun     time.Time `json:"next_run,omitempty"`
	State       string    `json:"state"`
	Error       string    `json:"error,omitempty"`
}

type Scheduler struct {
	mu     sync.RWMutex
	jobs   map[string]Job
	health map[string]Health
	locks  map[string]*sync.Mutex
	paused bool
	cancel context.CancelFunc
}

func NewScheduler(jobs []Job) *Scheduler {
	scheduler := &Scheduler{jobs: map[string]Job{}, health: map[string]Health{}, locks: map[string]*sync.Mutex{}}
	for _, job := range jobs {
		if job.Interval <= 0 {
			job.Interval = time.Hour
		}
		if job.MaxAttempts <= 0 {
			job.MaxAttempts = 1
		}
		scheduler.jobs[job.Name] = job
		scheduler.locks[job.Name] = &sync.Mutex{}
		scheduler.health[job.Name] = Health{Name: job.Name, State: "pending"}
	}
	return scheduler
}

func (s *Scheduler) Start(parent context.Context) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.mu.Unlock()
	for name := range s.jobs {
		go s.loop(ctx, name)
	}
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.mu.Unlock()
}

func (s *Scheduler) SetPaused(paused bool) {
	s.mu.Lock()
	s.paused = paused
	s.mu.Unlock()
}

func (s *Scheduler) Paused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.paused
}

func (s *Scheduler) loop(ctx context.Context, name string) {
	for {
		s.mu.RLock()
		job := s.jobs[name]
		paused := s.paused
		s.mu.RUnlock()
		delay := job.Interval
		if job.Jitter > 0 {
			delay += time.Duration(rand.Int64N(int64(job.Jitter)))
		}
		if paused {
			delay = time.Second
		}
		s.setNextRun(name, time.Now().Add(delay).UTC())
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		s.mu.RLock()
		paused = s.paused
		s.mu.RUnlock()
		if !paused {
			_ = s.RunNow(ctx, name)
		}
	}
}

func (s *Scheduler) RunNow(ctx context.Context, name string) error {
	s.mu.RLock()
	job, exists := s.jobs[name]
	lock := s.locks[name]
	s.mu.RUnlock()
	if !exists {
		return errors.New("unknown scheduler job")
	}
	lock.Lock()
	defer lock.Unlock()
	s.markAttempt(name)
	var lastError error
	for attempt := 0; attempt < job.MaxAttempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<attempt) * 500 * time.Millisecond
			delay += time.Duration(rand.IntN(300)) * time.Millisecond
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if err := job.Run(ctx); err != nil {
			lastError = err
			continue
		}
		s.markSuccess(name)
		return nil
	}
	s.markFailure(name, lastError)
	return lastError
}

func (s *Scheduler) Health() []Health {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Health, 0, len(s.health))
	for _, health := range s.health {
		result = append(result, health)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (s *Scheduler) markAttempt(name string) {
	s.mu.Lock()
	health := s.health[name]
	health.LastAttempt = time.Now().UTC()
	health.State = "running"
	s.health[name] = health
	s.mu.Unlock()
}

func (s *Scheduler) markSuccess(name string) {
	s.mu.Lock()
	health := s.health[name]
	health.LastSuccess = time.Now().UTC()
	health.State = "healthy"
	health.Error = ""
	s.health[name] = health
	s.mu.Unlock()
}

func (s *Scheduler) markFailure(name string, err error) {
	s.mu.Lock()
	health := s.health[name]
	health.State = "failed"
	if err != nil {
		health.Error = err.Error()
	}
	s.health[name] = health
	s.mu.Unlock()
}

func (s *Scheduler) setNextRun(name string, next time.Time) {
	s.mu.Lock()
	health := s.health[name]
	health.NextRun = next
	s.health[name] = health
	s.mu.Unlock()
}
