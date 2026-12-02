# failpoint

A failpoint lets a test change what code does at a named point: take another branch. Code under
test asks a `*failpoint.Registry` whether a failpoint is on there. Without a registry, which is how
production runs, the question costs one nil check.

## Declare a key

Every failpoint has a key: a unique name and a description of where it fires and what tests use it
for. A switch is either on or off and carries no value.

```go
var SkipCache = failpoint.NewSwitch("billing.skipCache",
	"Fires before Load reads the cache. Tests turn it on to force the uncached path.")
```

`NewSwitch` panics if the name is declared twice or the description is empty, so declare each key
next to the code that checks it. The description is the key's documentation, so it needs no comment.

Chaos rules (see below) can fire any key at random unless it is declared `failpoint.NoChaos`, which
no rule can fire. Declare a key `NoChaos` if firing it is not legal behavior of the production
code, such as a test's synchronization point:

```go
var Barrier = failpoint.NewSwitch("billing.barrier", "...", failpoint.NoChaos)
```

## Check it in your code

```go
func (s *Service) Load(ctx context.Context) error {
	// s.failpoints is a *failpoint.Registry. It is nil unless failpoints are enabled.
	if s.failpoints != nil && SkipCache.Trip(s.failpoints) {
		return s.loadUncached(ctx)
	}
	// ...
}
```

The `s.failpoints != nil` guard is the idiom. With failpoints off the registry is nil, so the call
and the work of preparing its arguments, such as the scope, are skipped.

## Scope a failpoint

A call site can say what it knows about an execution, such as the tenant it runs for. The package
gives these facts no meaning: a `Dimension` is a name, and a scope is a list of dimension and value
pairs. The code that owns the concept declares the dimension.

```go
var Tenant = failpoint.NewDimension("tenant")

if s.failpoints != nil && SkipCache.Trip(s.failpoints, Tenant.Is(tenantID)) { ... }
```

A failpoint is registered with a matcher on one dimension (`Tenant.Is("a")`), or with none, in which
case it applies to every execution.

A call with a scope uses the first of these that is registered:

1. the failpoint whose matcher matches the scope,
2. the failpoint without a matcher.

A call without a scope only sees failpoints without a matcher.

A failpoint for one scope takes priority over the general one, even if it is off, so an off failpoint
leaves a tenant out of one that applies to everyone. With a general failpoint that is on, and one for
`t1` that is off:

```go
failpointtest.Inject(t, registry, SkipCache).On()
failpointtest.Inject(t, registry, SkipCache, failpointtest.Scoped(Tenant.Matches("t1")))
```

| Call | Failpoint that applies | `Trip` returns |
| --- | --- | --- |
| `SkipCache.Trip(registry, Tenant.Is("t1"))` | the one for `t1` | false |
| `SkipCache.Trip(registry, Tenant.Is("t2"))` | the general one | true |
| `SkipCache.Trip(registry)` | the general one | true |

A call site often knows less than a test names: it has a tenant ID, and the test names the tenant by
its name. `registry.AddScopeCompleter` adds a hook that adds the pairs a call site lacked, which the
code that owns the concept implements from what it has in memory. The registry calls it only when a
failpoint or rule for the key has a matcher on a dimension that the scope lacks, without holding a
lock, so it must be fast and must not block. A rule counts executions in the scope that the call
site gave, not the completed one.

## Trip it in a test

```go
registry := failpoint.NewRegistry()
svc := NewService(registry)

fp := failpointtest.Inject(t, registry, SkipCache, failpointtest.Scoped(Tenant.Matches("t1"))).On()

// svc.Load now takes the uncached path for tenant t1.
```

`failpointtest.Inject` removes the failpoint when the test ends, and fails the test if the failpoint
never fired, so a wrong key or scope can't make a test pass without testing anything. The error lists
the scopes that the key was executed in instead, to show what the call site reported. Pass
`failpointtest.MayNotFire()` if the test may legitimately never reach it. `fp.Disable()` turns the
failpoint off in the middle of a test. A failpoint is off until the test calls `On`.

## Chaos

Chaos fires keys at random from a seed, so a test or a cluster session can be repeated. It needs
no registered failpoint: a registry holds a list of rules, set with `registry.SetRules(seed, rules)`.

```go
err := registry.SetRules(42, []failpoint.Rule{
	{Key: "billing.*", ActivationProbability: 0.5, Probability: 0.1},
})
```

- `Key` is a declared key name or a pattern in which `*` matches any text. Rules fire switches only.
  A pattern never matches a `NoChaos` key, and a rule that names one is an error. A pattern that
  matches no key is valid.
- `Scope` limits the rule to the executions its `Matcher` matches.
- `ActivationProbability` is the chance that a matching key is on. It is decided once per key and
  rule, until the rule or the seed changes.
- `Probability` is the chance that an execution of an activated key fires.
- The first rule that matches the key and the scope decides, even if it did not activate the key.
  A rule with an activation probability of 0 keeps a key out of the rules after it. A rule that an
  earlier rule always decides first, such as `billing.charge` after `billing.*` with the same
  scope, is an error, so put the specific rule first.

Rules apply to a key only if no failpoint is registered for it and the scope, so a test's failpoint
always wins, even one that is off. A rule never makes `failpointtest.Inject` fail.

Every draw depends only on the seed, the key name and the execution number, so the same seed fires
the same executions. Executions are numbered per scope and the scope is not part of the draw, so
scopes that select the same rule see the same sequence of fires. `failpoint.Pick` makes a seeded
choice outside the keys, such as a setting's value, the same way.

`SetRules` replaces the list. A rule equal to one in the previous list keeps its counters, unless
the seed changes. An invalid list is rejected and nothing changes.

### Rules from data

To load rules from a configuration file, decode them to a `failpoint.RulesSpec` with
`failpoint.DecodeRules`, then resolve them with `Resolve`:

```yaml
seed: 42
rules:
  - key: billing.*
    activationProbability: 0.5
    probability: 0.1
  - key: billing.charge
    activationProbability: 1
    probability: 1
    scope:
      tenant: acme
```

```go
spec, err := failpoint.DecodeRules(raw) // an unknown field or a wrong type is an error
rules, err := spec.Resolve(map[string]failpoint.Dimension{"tenant": tenant})
err = registry.SetRules(*spec.Seed, rules)
```

- A `failpoint.Rule` with an unset probability has probability 0. In the data form, `RuleSpec`, both
  probabilities are required and `Resolve` returns an error for a rule that leaves one out, so a
  missing field is never read as a probability.
- `scope` is a dimension name and a value. The package has no dimensions of its own: the caller
  supplies the dimensions a scope may name, and `Resolve` returns an error for any other. A scope
  has at most one entry.
- `Resolve` validates the list as `SetRules` does. Without a `seed`, the caller picks one.

## Observe decisions

`registry.Observe(fn)` calls `fn` for every activation and fire decision, of rules and of
registered failpoints. `failpoint.TraceTo(w)` is an observer function that writes the chaos
decisions as lines that start with `CHAOS `, for a harness to parse and for repeating a test or a cluster session:

```go
stop := registry.Observe(failpoint.TraceTo(os.Stderr))
defer stop(ctx) // delivers what is queued
```

```
CHAOS event=activation key="billing.skipCache" rule="billing.*" active=true
CHAOS event=fire key="billing.skipCache" scope="tenant=t1" execution=1 action=On rule="billing.*"
```

Without an observer a fire costs one atomic load. With one, executions never wait for it: events go
through a bounded queue, and what does not fit is dropped, counted, and reported to the observer as
an `EventDropped` (`CHAOS event=dropped count=n`) that counts every dropped event, including fires of
registered failpoints, which the trace does not print. `fn` runs on one goroutine, never concurrently
with itself. The events that a goroutine causes arrive in its order. Across goroutines they arrive
in the order they were queued, which can differ from the order of the decisions; the `execution`
number gives that order for a key and scope under one rule; each rule numbers on its own. The activation of a key name arrives before its fires, as long as `SetRules` does not replace the
rules.
An observer sees only what is decided after it was added, so add it before the first execution.

## Inventory and coverage

`failpoint.Keys()` lists the declared keys with their description and class (`KeyClassChaos`, or
`KeyClassNoChaos` for a key declared `NoChaos`), sorted by name.

`registry.NeverExecuted()` lists the declared keys that no `Trip` call reached on the registry,
whether they fired or not, so a harness can report the sites that were never reached.
`registry.Configured()` says whether a failpoint or a rule was ever set, which a harness can use to
report only for registries that used them. Recording an execution reads a lock-free map and writes only
the first time a key is executed, so it costs a lookup and no allocation, and a nil registry
costs nothing.
