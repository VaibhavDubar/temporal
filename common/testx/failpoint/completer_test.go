package failpoint_test

import (
	"sync/atomic"
	"testing"

	"go.temporal.io/testx/failpoint"
	"go.temporal.io/testx/parallelsuite"
)

var completeSwitch = failpoint.NewSwitch("complete.a", "test key")

type completerSuite struct {
	parallelsuite.Suite[*completerSuite]
}

func TestCompleterSuite(t *testing.T) {
	parallelsuite.Run(t, &completerSuite{})
}

// regionOf completes the scope of a tenant with its region, and counts its calls.
func regionOf(calls *atomic.Int32) func(failpoint.Scope) failpoint.Scope {
	return func(scope failpoint.Scope) failpoint.Scope {
		calls.Add(1)
		for _, v := range scope {
			if v == tenant.Is("t1") {
				return append(scope, region.Is("r1"))
			}
		}
		return scope
	}
}

func (s *completerSuite) TestFailpoint() {
	s.Run("a failpoint matches a pair that the call site did not have", func(s *completerSuite) {
		var calls atomic.Int32
		registry := failpoint.NewRegistry()
		registry.AddScopeCompleter(regionOf(&calls))
		fp := failpoint.New(completeSwitch)
		fp.On()
		registry.Set(fp, region.Matches("r1"))

		s.True(completeSwitch.Trip(registry, tenant.Is("t1")))
		s.False(completeSwitch.Trip(registry, tenant.Is("t2")))
		s.EqualValues(2, calls.Load())
	})

	s.Run("the hook runs only when it can matter", func(s *completerSuite) {
		var calls atomic.Int32
		registry := failpoint.NewRegistry()
		registry.AddScopeCompleter(regionOf(&calls))

		completeSwitch.Trip(registry, tenant.Is("t1"))
		fp := failpoint.New(completeSwitch)
		fp.On()
		registry.Set(fp, failpoint.AnyScope)
		completeSwitch.Trip(registry, tenant.Is("t1"))
		s.Zero(calls.Load(), "nothing has a matcher")

		other := failpoint.New(completeSwitch)
		registry.Set(other, tenant.Matches("t1"))
		s.True(completeSwitch.Trip(registry, tenant.Is("t2")), "falls back to the failpoint without a matcher")
		s.Zero(calls.Load(), "the scope has a tenant, so the tenant matcher needs no completion")
	})

	s.Run("the hook may use the registry", func(s *completerSuite) {
		registry := failpoint.NewRegistry()
		fp := failpoint.New(completeSwitch)
		fp.On()
		registry.Set(fp, region.Matches("r1"))
		// A hook that ran under the lock of the registry would deadlock on the write.
		registry.AddScopeCompleter(func(scope failpoint.Scope) failpoint.Scope {
			registry.Set(failpoint.New(testSwitch), failpoint.AnyScope)
			return append(scope, region.Is("r1"))
		})
		s.True(completeSwitch.Trip(registry, tenant.Is("t1")))
	})
}

func (s *completerSuite) TestRules() {
	rule := failpoint.Rule{Key: "complete.*", Scope: region.Matches("r1"), ActivationProbability: 1, Probability: 0.5}

	s.Run("a rule matches a pair that the call site did not have", func(s *completerSuite) {
		var calls atomic.Int32
		registry := failpoint.NewRegistry()
		s.NoError(registry.SetRules(1, []failpoint.Rule{rule}))
		s.Equal("00000000", sequence(registry, completeSwitch, 8, tenant.Is("t1")), "without a completer the rule doesn't match")

		registry.AddScopeCompleter(regionOf(&calls))
		s.Contains(sequence(registry, completeSwitch, 8, tenant.Is("t1")), "1")
		s.EqualValues(8, calls.Load())
	})

	s.Run("a call site is counted in its own scope, completed or not", func(s *completerSuite) {
		var calls atomic.Int32
		registry := failpoint.NewRegistry()
		registry.AddScopeCompleter(regionOf(&calls))
		s.NoError(registry.SetRules(1, []failpoint.Rule{rule}))

		reference := failpoint.NewRegistry()
		s.NoError(reference.SetRules(1, []failpoint.Rule{rule}))
		want := sequence(reference, completeSwitch, 8, region.Is("r1"))

		// One call site knows the region, the other completes it. They don't share a counter, so
		// each sees the sequence of a first execution, whatever order they run in.
		s.Equal(want, sequence(registry, completeSwitch, 8, tenant.Is("t1")))
		s.Equal(want, sequence(registry, completeSwitch, 8, tenant.Is("t1"), region.Is("r1")))
		s.EqualValues(8, calls.Load(), "a call site that has the dimension isn't completed")
	})

	s.Run("a rule that decides first needs no completion", func(s *completerSuite) {
		var calls atomic.Int32
		registry := failpoint.NewRegistry()
		registry.AddScopeCompleter(regionOf(&calls))
		s.NoError(registry.SetRules(1, []failpoint.Rule{
			{Key: "complete.*", Scope: tenant.Matches("t1"), ActivationProbability: 1, Probability: 1},
			rule,
		}))
		s.Equal("1111", sequence(registry, completeSwitch, 4, tenant.Is("t1")))
		s.Zero(calls.Load())
	})
}

func (s *completerSuite) TestRemove() {
	var first, second atomic.Int32
	registry := failpoint.NewRegistry()
	fp := failpoint.New(completeSwitch)
	fp.On()
	registry.Set(fp, region.Matches("r1"))
	removeFirst := registry.AddScopeCompleter(regionOf(&first))
	removeSecond := registry.AddScopeCompleter(regionOf(&second))

	s.True(completeSwitch.Trip(registry, tenant.Is("t1")))
	s.EqualValues(1, first.Load())
	s.EqualValues(1, second.Load())

	removeSecond()
	s.True(completeSwitch.Trip(registry, tenant.Is("t1")), "the other hook stays")
	s.EqualValues(2, first.Load())
	s.EqualValues(1, second.Load())

	removeFirst()
	s.False(completeSwitch.Trip(registry, tenant.Is("t1")))
	s.EqualValues(2, first.Load())

	s.NotPanics(func() {
		removeFirst()
		removeSecond()
	}, "removing again, after the last removal, does nothing")
}
