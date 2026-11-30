package await

import (
	"fmt"
	"os"
	"testing"
	"time"
)

const (
	attemptTimeoutEnvVar = "AWAIT_ATTEMPT_TIMEOUT"
	pollIntervalEnvVar   = "AWAIT_POLL_INTERVAL"
)

// defaultPollInterval is used when a call omits the poll interval or passes
// zero. The pollIntervalEnvVar environment variable overrides it.
const defaultPollInterval = 100 * time.Millisecond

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
	cfg.pollInterval = checkPollInterval(pollInterval)
	if cfg.pollInterval == 0 {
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

// Option customizes how [Require] and [RequireTrue] poll.
type Option func(*config)

// Poll sets how long to wait between attempts. Zero selects the default.
// It panics if interval is negative.
func Poll(interval time.Duration) Option {
	checkPollInterval(interval)
	return func(c *config) {
		if interval > 0 {
			c.pollInterval = interval
		}
	}
}

func checkPollInterval(interval time.Duration) time.Duration {
	if interval < 0 {
		panic(fmt.Sprintf("await: negative poll interval %v", interval)) //nolint:forbidigo // a negative interval is a programming error
	}
	return interval
}

// with returns the config with opts applied.
func (c config) with(opts []Option) config {
	for _, opt := range opts {
		if opt != nil {
			opt(&c)
		}
	}
	return c
}

// durationEnvVars lists the environment variables that hold durations.
var durationEnvVars = []string{attemptTimeoutEnvVar, pollIntervalEnvVar, softDeadlockTimeoutEnvVar, hardDeadlockTimeoutEnvVar}

// checkEnv fails the test if a duration environment variable is set to
// anything other than a positive Go duration, instead of ignoring it.
func checkEnv(tb testing.TB) {
	tb.Helper()
	for _, name := range durationEnvVars {
		s := os.Getenv(name)
		if s == "" {
			continue
		}
		if d, err := time.ParseDuration(s); err != nil || d <= 0 {
			tb.Fatalf("await: invalid %s %q: want a positive duration such as \"100ms\"", name, s)
		}
	}
}
