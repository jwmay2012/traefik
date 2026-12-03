package ratelimiter

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	ptypes "github.com/traefik/paerser/types"
	"github.com/traefik/traefik/v3/pkg/config/dynamic"
	"golang.org/x/time/rate"
)

func TestBucketTTLAllowsFullRefill(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		average int64
		period  time.Duration
		burst   int64
	}{
		{name: "large burst", average: 1, period: time.Second, burst: 60},
		{name: "fractional refill", average: 3, period: time.Second, burst: 10},
		{name: "reserved token", average: 2, period: time.Second, burst: 4},
		{name: "low rate", average: 1, period: 10 * time.Second, burst: 5},
		{name: "high rate", average: 200, period: time.Second, burst: 1},
		{name: "default burst and period", average: 1},
		{name: "unlimited", burst: 60},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for _, backend := range []string{"memory", "redis"} {
				t.Run(backend, func(t *testing.T) {
					rl := newRefillTestLimiter(t, dynamic.RateLimit{Average: test.average, Period: ptypes.Duration(test.period), Burst: test.burst}, backend)
					var ttl int
					switch l := rl.limiter.(type) {
					case *inMemoryRateLimiter:
						ttl = l.ttl
					case *redisLimiter:
						ttl = l.ttl
					}
					require.Positive(t, ttl)
					if rl.rate == rate.Inf {
						require.Equal(t, 2, ttl)
						return
					}

					// At the worst fractional-second boundary ttlmap can expire
					// almost a second early. Even then a bucket must be full,
					// including the debt from the longest accepted reservation.
					earliestExpiry := float64(ttl - 1)
					fullAfter := float64(max(test.burst, 1))/float64(rl.rate) + rl.maxDelay.Seconds()
					require.GreaterOrEqual(t, earliestExpiry, fullAfter)
				})
			}
		})
	}
}

func TestIdleBucketDoesNotResetBurst(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			t.Parallel()
			rl := newRefillTestLimiter(t, dynamic.RateLimit{Average: 1, Burst: 60}, backend)
			accepted := func() int {
				n := 0
				for range 60 {
					delay, err := rl.limiter.Allow(context.Background(), "client")
					require.NoError(t, err)
					if delay != nil && *delay <= rl.maxDelay {
						n++
					}
				}
				return n
			}
			require.Equal(t, 60, accepted())
			time.Sleep(3 * time.Second)
			// A short idle gap earns a few tokens, not a second full burst.
			n := accepted()
			require.GreaterOrEqual(t, n, 3)
			require.LessOrEqual(t, n, 5)
		})
	}
}

func newRefillTestLimiter(t *testing.T, config dynamic.RateLimit, backend string) *rateLimiter {
	t.Helper()
	if backend == "redis" {
		config.Redis = &dynamic.Redis{Endpoints: []string{"localhost:6379"}}
	}
	h, err := New(t.Context(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), config, "refill-test")
	require.NoError(t, err)
	rl := h.(*rateLimiter)
	if l, ok := rl.limiter.(*redisLimiter); ok {
		require.NoError(t, l.client.(redis.UniversalClient).Close())
		l.client = newMockRedisClient(l.ttl)
	}
	return rl
}
