package await_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/testx/await"
	"go.temporal.io/testx/parallelsuite"
)

type configSuite struct {
	parallelsuite.Suite[*configSuite]
}

func TestConfig(t *testing.T) {
	parallelsuite.Run(t, &configSuite{})
}

// defaultPollInterval mirrors the package's default.
const defaultPollInterval = 100 * time.Millisecond

// pollGaps runs poll until it has failed twice and returns the time between the three attempts.
// It runs in a synctest bubble, so the gaps are exact.
func (s *configSuite) pollGaps(poll func(ctx context.Context, tb *recordingTB, attempt func() bool)) []time.Duration {
	var gaps []time.Duration
	s.Synctest(func(s *configSuite) {
		var times []time.Time
		attempt := func() bool {
			times = append(times, time.Now())
			return len(times) == 3
		}
		tb := newRecordingTB()
		tb.run(func() { poll(s.T().Context(), tb, attempt) })
		s.False(tb.Failed())
		s.Len(times, 3)
		for i := 1; i < len(times); i++ {
			gaps = append(gaps, times[i].Sub(times[i-1]))
		}
	})
	return gaps
}

func (s *configSuite) TestRequireUsesTheDefaultWhenOmitted() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.Require(ctx, tb, func(t *await.T) {
			if !attempt() {
				t.Fail()
			}
		}, time.Minute)
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *configSuite) TestRequireUsesAnExplicitInterval() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.Require(ctx, tb, func(t *await.T) {
			if !attempt() {
				t.Fail()
			}
		}, time.Minute, await.Poll(250*time.Millisecond))
	})
	s.Equal([]time.Duration{250 * time.Millisecond, 250 * time.Millisecond}, gaps)
}

func (s *configSuite) TestRequireTrueUsesTheDefaultWhenOmitted() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTrue(tb, attempt, time.Minute)
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *configSuite) TestAZeroIntervalSelectsTheDefault() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTruef(tb, attempt, time.Minute, 0, "waiting")
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *configSuite) TestAZeroPollSelectsTheDefault() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTrue(tb, attempt, time.Minute, await.Poll(0))
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *configSuite) TestTheLastPollWins() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTrue(tb, attempt, time.Minute, await.Poll(time.Second), nil, await.Poll(40*time.Millisecond))
	})
	s.Equal([]time.Duration{40 * time.Millisecond, 40 * time.Millisecond}, gaps)
}

// TestConfig_PollIntervalEnvVar is not part of the suite because t.Setenv forbids parallel tests.
func TestConfig_PollIntervalEnvVar(t *testing.T) { //nolint:parallelsuitelint // t.Setenv forbids parallel tests
	t.Setenv("AWAIT_POLL_INTERVAL", "30ms")
	synctest.Test(t, func(t *testing.T) {
		var times []time.Time
		tb := newRecordingTB()
		tb.run(func() {
			await.RequireTrue(tb, func() bool {
				times = append(times, time.Now())
				return len(times) == 3
			}, time.Minute)
		})
		require.False(t, tb.Failed())
		require.Equal(t, 30*time.Millisecond, times[1].Sub(times[0]))
		require.Equal(t, 30*time.Millisecond, times[2].Sub(times[1]))
	})
	t.Run("explicit interval wins", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var times []time.Time
			tb := newRecordingTB()
			tb.run(func() {
				await.RequireTrue(tb, func() bool {
					times = append(times, time.Now())
					return len(times) == 2
				}, time.Minute, await.Poll(70*time.Millisecond))
			})
			require.False(t, tb.Failed())
			require.Equal(t, 70*time.Millisecond, times[1].Sub(times[0]))
		})
	})
}

// TestConfig_InvalidPollIntervalEnvVar is not part of the suite because t.Setenv forbids parallel tests.
func TestConfig_InvalidPollIntervalEnvVar(t *testing.T) { //nolint:parallelsuitelint // t.Setenv forbids parallel tests
	for _, value := range []string{"nope", "0s", "-1s"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("AWAIT_POLL_INTERVAL", value)
			synctest.Test(t, func(t *testing.T) {
				var times []time.Time
				tb := newRecordingTB()
				tb.run(func() {
					await.RequireTrue(tb, func() bool {
						times = append(times, time.Now())
						return len(times) == 2
					}, time.Minute)
				})
				require.False(t, tb.Failed())
				require.Equal(t, defaultPollInterval, times[1].Sub(times[0]))
			})
		})
	}
}

func (s *configSuite) TestANegativeIntervalPanics() {
	s.PanicsWithValue("await: negative poll interval -1ms", func() { await.Poll(-time.Millisecond) })
	tb := newRecordingTB()
	s.PanicsWithValue("await: negative poll interval -1ms", func() {
		await.RequireTruef(tb, func() bool { return true }, time.Second, -time.Millisecond, "waiting")
	})
}
