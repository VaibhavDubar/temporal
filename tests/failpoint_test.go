package tests

import (
	"testing"
	"time"

	"go.temporal.io/server/common/dynamicconfig"
	"go.temporal.io/server/common/testing/failpointscope"
	"go.temporal.io/server/common/testing/parallelsuite"
	"go.temporal.io/server/service/matching"
	"go.temporal.io/server/tests/testcore"
	"go.temporal.io/testx/failpoint"
	"go.temporal.io/testx/failpoint/failpointtest"
)

type failpointSuite struct {
	parallelsuite.Suite[*failpointSuite]
}

func TestFailpointSuite(t *testing.T) {
	parallelsuite.Run(t, &failpointSuite{})
}

// TestChaosRules checks that the rules of testing.failpointRules reach the registry of a running
// server, at startup and again after a change of the setting.
func (s *failpointSuite) TestChaosRules() {
	// The test runs on a dedicated cluster whose servers fire rules with the seed through the
	// testing.failpointRules dynamic config setting, like a deployment would. The setting is global,
	// so the test needs a dedicated cluster.
	env := testcore.NewEnv(s.T(),
		testcore.WithDedicatedCluster(),
		testcore.WithDynamicConfig(dynamicconfig.TestingFailpointRules, failpoint.RulesSpec{
			Seed:  new(uint64(42)),
			Rules: []failpoint.RuleSpec{{Key: matching.SkipSyncMatch.Name(), ActivationProbability: new(1.0), Probability: new(1.0)}},
		}),
	)
	registry := testcore.FailpointRegistry(env.GetTestCluster())
	scope := failpointscope.Scope(env.NamespaceID(), env.Namespace())
	tripped := func() bool { return matching.SkipSyncMatch.Trip(registry, scope...) }

	s.RunSequential("the rule that the server started with fires", func(s *failpointSuite) {
		s.True(tripped())
	})

	s.RunSequential("a rule that never fires replaces it", func(s *failpointSuite) {
		env.OverrideDynamicConfig(dynamicconfig.TestingFailpointRules, failpoint.RulesSpec{
			Rules: []failpoint.RuleSpec{{Key: matching.SkipSyncMatch.Name(), ActivationProbability: new(1.0), Probability: new(0.0)}},
		})
		s.AwaitTrue(func() bool { return !tripped() }, 10*time.Second, 50*time.Millisecond)
	})

	s.RunSequential("a rule for a key pattern replaces that", func(s *failpointSuite) {
		env.OverrideDynamicConfig(dynamicconfig.TestingFailpointRules, failpoint.RulesSpec{
			Rules: []failpoint.RuleSpec{{Key: "matching.*", ActivationProbability: new(1.0), Probability: new(1.0)}},
		})
		s.AwaitTrue(tripped, 10*time.Second, 50*time.Millisecond)
	})
}

// TestNamespaceCompletion checks that a failpoint and a rule for the name of a namespace apply to a
// call site that knows only the ID of the namespace.
func (s *failpointSuite) TestNamespaceCompletion() {
	// Like TestChaosRules, the test needs a dedicated cluster for the global setting.
	env := testcore.NewEnv(s.T(),
		testcore.WithDedicatedCluster(),
		testcore.WithDynamicConfig(dynamicconfig.TestingFailpointRules, failpoint.RulesSpec{Seed: new(uint64(42))}),
	)
	registry := testcore.FailpointRegistry(env.GetTestCluster())
	name := env.Namespace().String()
	idOnly := failpointscope.Scope(env.NamespaceID(), "")
	nameOnly := failpointscope.Scope("", env.Namespace())

	s.RunSequential("failpoint", func(s *failpointSuite) {
		fp := failpointtest.Inject(s.T(), registry, matching.SkipSyncMatch,
			failpointtest.Scoped(failpointscope.Namespace.Matches(name)))
		fp.On()
		// The namespace cache learns of a new namespace on its refresh.
		s.AwaitTrue(func() bool { return matching.SkipSyncMatch.Trip(registry, idOnly...) }, 10*time.Second, 50*time.Millisecond)
	})

	s.RunSequential("rule", func(s *failpointSuite) {
		other := "other-" + name
		env.OverrideDynamicConfig(dynamicconfig.TestingFailpointRules, failpoint.RulesSpec{
			Rules: []failpoint.RuleSpec{
				{Key: matching.SkipSyncMatch.Name(), Scope: map[string]string{"namespace": other}, ActivationProbability: new(1.0), Probability: new(0.0)},
				{Key: matching.SkipSyncMatch.Name(), Scope: map[string]string{"namespace": name}, ActivationProbability: new(1.0), Probability: new(1.0)},
			},
		})
		s.AwaitTrue(func() bool { return matching.SkipSyncMatch.Trip(registry, idOnly...) }, 10*time.Second, 50*time.Millisecond)
		s.True(matching.SkipSyncMatch.Trip(registry, nameOnly...))
		s.False(matching.SkipSyncMatch.Trip(registry, failpointscope.Scope("", "elsewhere")...))
	})
}
