package openai

import (
	"context"
	"errors"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	maxAttempts    = 3
	initialBackoff = time.Second
)

func withRetry(ctx context.Context, backoff time.Duration, fn func() error) error {
	if backoff <= 0 {
		backoff = initialBackoff
	}
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = fn(); err == nil {
			return nil
		}
		var recordErr *callRecordError
		if errors.As(err, &recordErr) {
			return err
		}
		wait := backoff
		var apiErr *provider.APIError
		if errors.As(err, &apiErr) {
			if apiErr.Kind != "" || !provider.RetryableStatus(apiErr.StatusCode) {
				return err
			}
			wait = max(wait, apiErr.RetryAfter)
		}
		if attempt == maxAttempts-1 {
			break
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
	}
	return err
}
