package failpoint

import (
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

// registration is a failpoint and the executions that it applies to.
type registration struct {
	matcher Matcher
	entry   entry
	// facade is the failpoint as the test sees it, which Get returns.
	facade any
}

// Registry manages failpoint instances.
// It provides thread-safe operations to register and query failpoints.
type Registry struct {
	mu sync.RWMutex
	// failpoints holds the registrations of each key name. A name has few registrations, so lookup
	// walks them.
	failpoints map[string][]registration
	// mayFire is true while a failpoint is registered. It is updated under mu, and read without it
	// by Get and lookup, so a lookup in an empty registry doesn't take the lock.
	mayFire atomic.Bool

	rulesMu sync.Mutex
	// rules holds the rules that SetRules set, nil when there are none. Executions read it without
	// a lock; SetRules replaces it whole.
	rules atomic.Pointer[ruleList]

	// completers holds the scope completers, nil while there are none. AddScopeCompleter replaces it
	// as a whole, under completersMu.
	completers   atomic.Pointer[[]*completer]
	completersMu sync.Mutex

	// configured is set once a failpoint or a rule was set, and then stays set.
	configured atomic.Bool
	// executed holds the names of the keys that were executed. It is read without a lock, and
	// only written on the first execution of a name, so no execution contends on it.
	executed syncMap[string, struct{}]

	// observers is nil without observers; Observe replaces it as a whole, under observersMu.
	observers   atomic.Pointer[[]*observer]
	observersMu sync.Mutex
}

// NewRegistry creates a new failpoint registry for testing.
func NewRegistry() *Registry {
	return &Registry{
		failpoints: make(map[string][]registration),
	}
}

// Get retrieves the failpoint that is registered for key with exactly matcher. Returns nil if
// not found.
func (r *Registry) Get[F failpointFacade](key KeyOf[F], matcher Matcher) F {
	var none F
	if !r.mayFire.Load() {
		return none
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, reg := range r.failpoints[key.Name()] {
		if reg.matcher == matcher {
			// A failpoint of another type, registered under the name of the key, is not the
			// key's.
			if typed, ok := reg.facade.(F); ok {
				return typed
			}
			return none
		}
	}
	return none
}

// completer is a hook of AddScopeCompleter. It is a pointer so that removing it finds it again.
type completer struct {
	complete func(Scope) Scope
}

// AddScopeCompleter adds a hook that completes the scope of an execution with the pairs that its
// call site did not know, so that a failpoint or rule whose matcher is on another dimension of the
// same thing can match. The hook receives a copy of the scope and returns it with the pairs added.
// The hooks run in the order of their addition, each on the result of the previous. It returns a
// function that removes the hook; it is safe to call more than once. Several owners of one
// registry, such as services that stop at different times, can use their own independently.
//
// The hooks run only when a failpoint or rule for the key has a matcher on a dimension that the
// scope lacks, and nothing earlier in the lookup order has already decided. They run on the
// goroutine of the execution without a lock of the registry, so they may use the registry, but must
// be fast and must not block. The counters of rules are selected by the scope of the call site, not
// the completed one, so completing doesn't move an execution to another counter.
func (r *Registry) AddScopeCompleter(complete func(Scope) Scope) (remove func()) {
	c := &completer{complete: complete}
	r.completersMu.Lock()
	defer r.completersMu.Unlock()
	var next []*completer
	if cur := r.completers.Load(); cur != nil {
		next = slices.Clone(*cur)
	}
	next = append(next, c)
	r.completers.Store(&next)
	return func() {
		r.completersMu.Lock()
		defer r.completersMu.Unlock()
		cur := r.completers.Load()
		if cur == nil {
			return
		}
		var rest []*completer
		for _, o := range *cur {
			if o != c {
				rest = append(rest, o)
			}
		}
		if len(rest) == 0 {
			r.completers.Store(nil)
			return
		}
		r.completers.Store(&rest)
	}
}

// completeFunc returns the function that applies the hooks, nil if there are none.
func (r *Registry) completeFunc() func(Scope) Scope {
	list := r.completers.Load()
	if list == nil {
		return nil
	}
	return func(scope Scope) Scope {
		for _, c := range *list {
			scope = c.complete(scope)
		}
		return scope
	}
}

// lookup returns the failpoint that applies to the execution of name in scope. It takes a
// registration whose matcher matches the scope before one that matches any scope, even if the
// failpoint of the first is off. If canComplete, it also reports whether a registration that
// precedes the result has a matcher on a dimension that the scope lacks, so completing the scope
// could change the result.
func (r *Registry) lookup(name string, scope Scope, canComplete bool) (_ entry, incomplete bool) {
	if !r.mayFire.Load() {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var fallback entry
	for _, reg := range r.failpoints[name] {
		switch {
		case reg.matcher.any():
			fallback = reg.entry
		case reg.matcher.matches(scope):
			return reg.entry, incomplete
		default:
			incomplete = incomplete || (canComplete && reg.matcher.missingFrom(scope))
		}
	}
	return fallback, incomplete
}

// noteMisses tells the failpoints registered for name that an execution in scope was not one that
// any of them applies to. Only the failpoints that asked to record it remember it.
func (r *Registry) noteMisses(name string, scope Scope) {
	if !r.mayFire.Load() {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, reg := range r.failpoints[name] {
		reg.entry.misses().noteMiss(scope)
	}
}

// resolve returns the failpoint that applies to the execution of name in scope, which the caller
// executes. If none applies and rules is true, the first rule that matches decides instead, and
// ruleFired reports whether it fires.
func (r *Registry) resolve(name string, scope Scope, rules bool) (fp entry, ruleFired bool) {
	complete := r.completeFunc()
	matchScope, completed := scope, false
	fp, incomplete := r.lookup(name, matchScope, complete != nil)
	if incomplete {
		// The hook runs without the lock of lookup. It gets a copy, so that the scope of the
		// call site doesn't escape on the path that doesn't complete.
		matchScope, completed = complete(slices.Clone(scope)), true
		fp, _ = r.lookup(name, matchScope, false)
	}
	if fp != nil {
		return fp, false
	}
	// No registration applies, even after the scope was completed: tell the ones that record why
	// they did not fire.
	r.noteMisses(name, scope)
	if !rules {
		return nil, false
	}
	return nil, r.fireRule(name, scope, matchScope, completed, complete)
}

// Set registers fp for its key and matcher, replacing the failpoint registered for the same key
// and matcher, if any. A replaced failpoint is disabled, which releases the executions that it
// blocks or pauses. It panics if fp is nil or its key has an empty name.
func (r *Registry) Set[F failpointFacade](fp F, matcher Matcher) {
	// A typed nil pointer is a nil failpoint too.
	if v := reflect.ValueOf(fp); !v.IsValid() || v.IsNil() {
		//nolint:forbidigo // registering a nil failpoint is a programming error
		panic("failpoint: nil failpoint")
	}
	e := engineOf(fp)
	if e == nil {
		//nolint:forbidigo // registering a nil failpoint is a programming error
		panic("failpoint: nil failpoint")
	}
	name := e.keyName()
	if name == "" {
		//nolint:forbidigo // registering a failpoint with an empty key name is a programming error
		panic("failpoint: empty key name")
	}
	var replaced entry
	r.mu.Lock()
	regs := r.failpoints[name]
	replacing := false
	for i := range regs {
		if regs[i].matcher == matcher {
			replaced, regs[i].entry, regs[i].facade = regs[i].entry, e, fp
			replacing = true
			break
		}
	}
	if !replacing {
		r.failpoints[name] = append(regs, registration{matcher: matcher, entry: e, facade: fp})
		r.mayFire.Store(true)
		r.configured.Store(true)
	}
	r.mu.Unlock()
	if replaced != nil && replaced != e {
		replaced.Disable()
	}
}

// Delete removes the failpoint registered for key and matcher, if any, and disables it, which
// releases the executions that it blocks or pauses.
func (r *Registry) Delete(key AnyKey, matcher Matcher) {
	var removed entry
	r.mu.Lock()
	regs := r.failpoints[key.Name()]
	for i := range regs {
		if regs[i].matcher == matcher {
			removed = regs[i].entry
			regs = append(regs[:i:i], regs[i+1:]...)
			break
		}
	}
	if len(regs) == 0 {
		delete(r.failpoints, key.Name())
	} else {
		r.failpoints[key.Name()] = regs
	}
	r.mayFire.Store(len(r.failpoints) > 0)
	r.mu.Unlock()
	if removed != nil {
		removed.Disable()
	}
}

// markExecuted records that the key name was executed.
func (r *Registry) markExecuted(name string) {
	if _, ok := r.executed.load(name); !ok {
		r.executed.loadOrStore(name, struct{}{})
	}
}

// NeverExecuted returns the declared keys that no Trip or Execute call executed on the registry, sorted by
// name. A key executed under a rule or failpoint of any scope counts, whether it fired or not, and
// so does an execution that no failpoint or rule applied to.
func (r *Registry) NeverExecuted() []KeyInfo {
	var never []KeyInfo
	for _, k := range Keys() {
		if _, ok := r.executed.load(k.Name); !ok {
			never = append(never, k)
		}
	}
	return never
}

// Configured reports whether a failpoint or a rule was ever set, which tells a harness whether a
// report of NeverExecuted is worth its readers' attention.
func (r *Registry) Configured() bool {
	return r.configured.Load()
}
