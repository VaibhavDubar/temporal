package await_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/testx/await"
)

const (
	defaultPollInterval    = 100 * time.Millisecond
	defaultMaxPollInterval = 5 * time.Second
)

// pollFunc waits on attempt with some await call.
type pollFunc func(ctx context.Context, tb *recordingTB, attempt func() bool)

// pollGap returns the time between two attempts of poll, which fails the first one.
// It runs in a synctest bubble, so the gap is exact.
func pollGap(t *testing.T, poll pollFunc) time.Duration {
	t.Helper()
	var gap time.Duration
	synctest.Test(t, func(t *testing.T) {
		var times []time.Time
		attempt := func() bool {
			times = append(times, time.Now())
			return len(times) == 2
		}
		tb := newRecordingTB()
		tb.run(func() { poll(t.Context(), tb, attempt) })
		require.False(t, tb.Failed())
		gap = times[1].Sub(times[0])
	})
	return gap
}

func requireTrue(opts ...await.Option) pollFunc {
	return func(_ context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTrue(tb, attempt, time.Minute, opts...)
	}
}

type pollCase struct {
	name   string
	env    string
	maxEnv string
	poll   pollFunc
	want   time.Duration
}

func runPollCases(t *testing.T, cases []pollCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv("AWAIT_POLL_INTERVAL", tc.env)
			}
			if tc.maxEnv != "" {
				t.Setenv("AWAIT_MAX_POLL_INTERVAL", tc.maxEnv)
			}
			require.Equal(t, tc.want, pollGap(t, tc.poll))
		})
	}
}

func TestConfig_PollInterval(t *testing.T) { //nolint:parallelsuitelint // t.Setenv forbids parallel tests
	t.Run("default", func(t *testing.T) {
		runPollCases(t, []pollCase{
			{
				name: "Require",
				poll: func(ctx context.Context, tb *recordingTB, attempt func() bool) {
					await.Require(ctx, tb, func(at *await.T) {
						if !attempt() {
							at.Fail()
						}
					}, time.Minute)
				},
				want: defaultPollInterval,
			},
			{name: "RequireTrue", poll: requireTrue(), want: defaultPollInterval},
			{
				name: "zero interval in a formatted variant",
				poll: func(_ context.Context, tb *recordingTB, attempt func() bool) {
					await.RequireTruef(tb, attempt, time.Minute, 0, "waiting")
				},
				want: defaultPollInterval,
			},
		})
	})

	t.Run("Poll option", func(t *testing.T) {
		runPollCases(t, []pollCase{
			{name: "sets the interval", poll: requireTrue(await.Poll(250 * time.Millisecond)), want: 250 * time.Millisecond},
			{name: "zero selects the default", poll: requireTrue(await.Poll(0)), want: defaultPollInterval},
			{name: "above the maximum stays exact", poll: requireTrue(await.Poll(10 * time.Second)), want: 10 * time.Second},
			{
				name: "last one wins",
				poll: requireTrue(await.Poll(time.Second), nil, await.Poll(40*time.Millisecond)),
				want: 40 * time.Millisecond,
			},
		})
	})

	t.Run("AWAIT_POLL_INTERVAL", func(t *testing.T) {
		runPollCases(t, []pollCase{
			{name: "overrides the default", env: "30ms", poll: requireTrue(), want: 30 * time.Millisecond},
			{name: "loses to Poll", env: "30ms", poll: requireTrue(await.Poll(70 * time.Millisecond)), want: 70 * time.Millisecond},
		})
	})

	t.Run("AWAIT_MAX_POLL_INTERVAL", func(t *testing.T) {
		runPollCases(t, []pollCase{
			{name: "caps the default", maxEnv: "20ms", poll: requireTrue(), want: 20 * time.Millisecond},
			{name: "caps AWAIT_POLL_INTERVAL", env: "1s", maxEnv: "300ms", poll: requireTrue(), want: 300 * time.Millisecond},
			{name: "caps AWAIT_POLL_INTERVAL at the default maximum", env: "10s", poll: requireTrue(), want: defaultMaxPollInterval},
			{name: "a raised cap admits AWAIT_POLL_INTERVAL", env: "10s", maxEnv: "30s", poll: requireTrue(), want: 10 * time.Second},
			{name: "does not cap an explicit Poll", maxEnv: "200ms", poll: requireTrue(await.Poll(time.Second)), want: time.Second},
		})
	})

	t.Run("negative interval panics", func(t *testing.T) {
		const msg = "await: negative poll interval -1ms"
		t.Run("Poll", func(t *testing.T) {
			require.PanicsWithValue(t, msg, func() { await.Poll(-time.Millisecond) })
		})
		t.Run("formatted variant", func(t *testing.T) {
			require.PanicsWithValue(t, msg, func() {
				await.RequireTruef(newRecordingTB(), func() bool { return true }, time.Second, -time.Millisecond, "waiting")
			})
		})
	})
}
