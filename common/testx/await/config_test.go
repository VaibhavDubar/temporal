package await

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestConfig_OverrideAttemptTimeout(t *testing.T) {
	t.Setenv(attemptTimeoutEnvVar, "250ms")

	cfg := newConfig()
	require.Equal(t, 250*time.Millisecond, cfg.attemptTimeout)
}

func TestConfig_OverridePollInterval(t *testing.T) { //nolint:parallelsuitelint // package-internal test: parallelsuite imports await
	t.Setenv(pollIntervalEnvVar, "30ms")

	require.Equal(t, 30*time.Millisecond, legacyConfig(time.Second, 0, "").pollInterval)
	require.Equal(t, 70*time.Millisecond, legacyConfig(time.Second, 70*time.Millisecond, "").pollInterval)
}

func TestConfig_InvalidPollIntervalEnvVarFallsBackToDefault(t *testing.T) { //nolint:parallelsuitelint // package-internal test: parallelsuite imports await
	for _, value := range []string{"nope", "0s", "-1s"} {
		t.Setenv(pollIntervalEnvVar, value)
		require.Equal(t, defaultPollInterval, legacyConfig(time.Second, 0, "").pollInterval, value)
	}
}

func TestConfig_ZeroPollIntervalSelectsDefault(t *testing.T) { //nolint:parallelsuitelint // package-internal test: parallelsuite imports await
	require.Equal(t, defaultPollInterval, legacyConfig(time.Second, 0, "").pollInterval)
	require.Equal(t, defaultPollInterval, legacyConfig(time.Second, 0, "").with([]Option{Poll(0)}).pollInterval)
}

func TestConfig_PollOptions(t *testing.T) { //nolint:parallelsuitelint // package-internal test: parallelsuite imports await
	cfg := legacyConfig(time.Second, 0, "").with([]Option{Poll(time.Second), nil, Poll(40 * time.Millisecond)})
	require.Equal(t, 40*time.Millisecond, cfg.pollInterval)
}

func TestConfig_NegativePollIntervalPanics(t *testing.T) { //nolint:parallelsuitelint // package-internal test: parallelsuite imports await
	require.PanicsWithValue(t, "await: negative poll interval -1ms", func() { Poll(-time.Millisecond) })
	require.PanicsWithValue(t, "await: negative poll interval -1ms", func() { legacyConfig(time.Second, -time.Millisecond, "") })
}
