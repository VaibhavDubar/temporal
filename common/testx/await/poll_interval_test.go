package await_test

import (
	"context"
	"testing"
	"time"

	"go.temporal.io/testx/await"
	"go.temporal.io/testx/parallelsuite"
)

type pollIntervalSuite struct {
	parallelsuite.Suite[*pollIntervalSuite]
}

func TestPollInterval(t *testing.T) {
	parallelsuite.Run(t, &pollIntervalSuite{})
}

// defaultPollInterval mirrors the package's default.
const defaultPollInterval = 100 * time.Millisecond

// pollGaps runs poll until it has failed twice and returns the time between the three attempts.
// It runs in a synctest bubble, so the gaps are exact.
func (s *pollIntervalSuite) pollGaps(poll func(ctx context.Context, tb *recordingTB, attempt func() bool)) []time.Duration {
	var gaps []time.Duration
	s.Synctest(func(s *pollIntervalSuite) {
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

func (s *pollIntervalSuite) TestRequireUsesTheDefaultWhenOmitted() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.Require(ctx, tb, func(t *await.T) {
			if !attempt() {
				t.Fail()
			}
		}, time.Minute)
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *pollIntervalSuite) TestRequireUsesAnExplicitInterval() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.Require(ctx, tb, func(t *await.T) {
			if !attempt() {
				t.Fail()
			}
		}, time.Minute, 250*time.Millisecond)
	})
	s.Equal([]time.Duration{250 * time.Millisecond, 250 * time.Millisecond}, gaps)
}

func (s *pollIntervalSuite) TestRequireTrueUsesTheDefaultWhenOmitted() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTrue(tb, attempt, time.Minute)
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *pollIntervalSuite) TestANonPositiveIntervalSelectsTheDefault() {
	gaps := s.pollGaps(func(ctx context.Context, tb *recordingTB, attempt func() bool) {
		await.RequireTruef(tb, attempt, time.Minute, 0, "waiting")
	})
	s.Equal([]time.Duration{defaultPollInterval, defaultPollInterval}, gaps)
}

func (s *pollIntervalSuite) TestAtMostOneIntervalIsAccepted() {
	tb := newRecordingTB()
	tb.run(func() {
		await.RequireTrue(tb, func() bool { return true }, time.Second, time.Millisecond, time.Millisecond)
	})
	s.True(tb.Failed())
	s.Contains(tb.fatals(), "expected at most one poll interval, got 2")
}
