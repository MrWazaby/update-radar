package sources

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

type RetryClient struct {
	Client      *http.Client
	MaxAttempts int
	Sleep       func(context.Context, time.Duration) error
}

func (c *RetryClient) Do(request *http.Request) (*http.Response, error) {
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 3
	}
	var response *http.Response
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<attempt) * 300 * time.Millisecond
			delay += time.Duration(rand.IntN(250)) * time.Millisecond
			if sleepErr := c.sleep(request.Context(), delay); sleepErr != nil {
				return nil, sleepErr
			}
		}
		response, err = client.Do(request.Clone(request.Context()))
		if err != nil {
			continue
		}
		if !retryableStatus(response.StatusCode) {
			return response, nil
		}
		delay := retryDelay(response)
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		response.Body.Close()
		if delay > 0 {
			if sleepErr := c.sleep(request.Context(), delay); sleepErr != nil {
				return nil, sleepErr
			}
		}
	}
	return response, err
}

func (c *RetryClient) sleep(ctx context.Context, delay time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retryableStatus(status int) bool {
	if status == http.StatusTooManyRequests || status == http.StatusForbidden {
		return true
	}
	return status >= 500
}

func retryDelay(response *http.Response) time.Duration {
	value := response.Header.Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if timestamp, err := http.ParseTime(value); err == nil && time.Until(timestamp) > 0 {
		return time.Until(timestamp)
	}
	reset := response.Header.Get("X-RateLimit-Reset")
	if seconds, err := strconv.ParseInt(reset, 10, 64); err == nil {
		if delay := time.Until(time.Unix(seconds, 0)); delay > 0 {
			return delay
		}
	}
	return 0
}
