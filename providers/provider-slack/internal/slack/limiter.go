package slack

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// defaultRateLimitPause applies when Slack rate limits without a usable Retry-After.
const defaultRateLimitPause = time.Minute

// tier is a Slack Web API rate limit tier.
type tier int

const (
	tier2 tier = 2
	tier3 tier = 3
	tier4 tier = 4
)

// perMinute is the documented request budget of the tier.
func (t tier) perMinute() int {
	switch t {
	case tier2:
		return 20
	case tier3:
		return 50
	case tier4:
		return 100
	}
	return 20
}

func tierOf(method string) tier {
	switch method {
	case methodCreate, methodList, methodArchive, methodUnarchive, methodRename,
		methodSetTopic, methodSetPurpose, methodAdminDelete:
		return tier2
	case methodMembers, methodAuthTest: // auth.test is "Special", well above Tier 4.
		return tier4
	default:
		return tier3
	}
}

// Limiters holds one token bucket per Slack method. Create one per process and
// share it between all clients, because Slack limits are per app and method.
type Limiters struct {
	limit func(method string) rate.Limit
	now   func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	limiter *rate.Limiter

	mu          sync.Mutex
	pausedUntil time.Time
}

// NewLimiters returns limiters sized to each method's Slack rate limit tier.
func NewLimiters() *Limiters {
	return newLimiters(func(method string) rate.Limit {
		return rate.Every(time.Minute / time.Duration(tierOf(method).perMinute()))
	}, time.Now)
}

func newLimiters(limit func(method string) rate.Limit, now func() time.Time) *Limiters {
	return &Limiters{limit: limit, now: now, buckets: map[string]*bucket{}}
}

// NewUnlimitedLimiters returns limiters that never wait. For tests only.
func NewUnlimitedLimiters() *Limiters {
	return newLimiters(func(string) rate.Limit { return rate.Inf }, time.Now)
}

func (l *Limiters) bucket(method string) *bucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[method]
	if !ok {
		b = &bucket{limiter: rate.NewLimiter(l.limit(method), 1)}
		l.buckets[method] = b
	}
	return b
}

// wait blocks until method may be called. While the method is paused after a
// 429 it fails at once instead, so reconciles back off rather than queue up.
func (l *Limiters) wait(ctx context.Context, method string) error {
	b := l.bucket(method)

	b.mu.Lock()
	until := b.pausedUntil
	b.mu.Unlock()
	if now := l.now(); now.Before(until) {
		return rateLimited(method, until.Sub(now))
	}

	if err := b.limiter.Wait(ctx); err != nil {
		return fmt.Errorf("slack %s: waiting for the rate limiter: %w", method, err)
	}
	return nil
}

// pause stops calls to method for d.
func (l *Limiters) pause(method string, d time.Duration) {
	b := l.bucket(method)
	until := l.now().Add(d)

	b.mu.Lock()
	defer b.mu.Unlock()
	if until.After(b.pausedUntil) {
		b.pausedUntil = until
	}
}
