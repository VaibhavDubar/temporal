package await

import (
	"os"
	"testing"
	"time"
)

<<<<<<< HEAD
const (
	attemptTimeoutEnvVar = "AWAIT_ATTEMPT_TIMEOUT"
	pollIntervalEnvVar   = "AWAIT_POLL_INTERVAL"
)

// defaultPollInterval is used when a call omits the poll interval or passes a
// non-positive one. The pollIntervalEnvVar environment variable overrides it.
const defaultPollInterval = 100 * time.Millisecond
=======
const attemptTimeoutEnvVar = "AWAIT_ATTEMPT_TIMEOUT"
>>>>>>> stephanos/await-env-prefix

type config struct {
	totalTimeout   time.Duration
	pollInterval   time.Duration
	attemptTimeout time.Duration
	timeoutMsg     string
}

func newConfig() config {
	return config{
		attemptTimeout: envDuration(attemptTimeoutEnvVar, 10*time.Second),
	}
}

func legacyConfig(timeout, pollInterval time.Duration, timeoutMsg string) config {
	cfg := newConfig()
	cfg.totalTimeout = timeout
	cfg.pollInterval = pollInterval
	if cfg.pollInterval <= 0 {
		cfg.pollInterval = envDuration(pollIntervalEnvVar, defaultPollInterval)
	}
	cfg.timeoutMsg = timeoutMsg
	return cfg
}

func envDuration(name string, fallback time.Duration) time.Duration {
	if s := os.Getenv(name); s != "" {
		if d, err := time.ParseDuration(s); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}

// pollIntervalArg returns the single optional poll interval, or zero for the default.
func pollIntervalArg(tb testing.TB, intervals []time.Duration) time.Duration {
	tb.Helper()
	switch len(intervals) {
	case 0:
		return 0
	case 1:
		return intervals[0]
	default:
		tb.Fatalf("await: expected at most one poll interval, got %d", len(intervals))
		return 0
	}
}
