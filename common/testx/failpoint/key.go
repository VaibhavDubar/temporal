package failpoint

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

var (
	keysMu       sync.Mutex
	declaredKeys = map[string]keyInfo{}
)

type keyInfo struct {
	description string
	noChaos     bool
}

// KeyOption changes how a key is declared.
type KeyOption func(*keyInfo)

// NoChaos declares a key that rules never fire. Use it for a key whose firing is not legal
// behavior of the production code, such as a test's synchronization point. A pattern skips the key
// and a rule that names it is an error; a failpoint that a test registers still fires it.
func NoChaos(info *keyInfo) {
	info.noChaos = true
}

// KeyClass says whether rules can fire a key by pattern.
type KeyClass int

const (
	// KeyClassChaos is the class of a key that a pattern can fire.
	KeyClassChaos KeyClass = iota
	// KeyClassNoChaos is the class of a key declared with NoChaos.
	KeyClassNoChaos
)

func (c KeyClass) String() string {
	if c == KeyClassNoChaos {
		return "NoChaos"
	}
	return "Chaos"
}

// KeyInfo describes a declared key.
type KeyInfo struct {
	Name        string
	Description string
	Class       KeyClass
	// Switch is the key itself, for a harness that executes every declared key.
	Switch Switch
}

func (k keyInfo) info(name string) KeyInfo {
	class := KeyClassChaos
	if k.noChaos {
		class = KeyClassNoChaos
	}
	return KeyInfo{Name: name, Description: k.description, Class: class, Switch: Switch{name: name}}
}

// Keys returns the keys that were declared so far, sorted by name.
func Keys() []KeyInfo {
	keysMu.Lock()
	defer keysMu.Unlock()
	keys := make([]KeyInfo, 0, len(declaredKeys))
	for name, info := range declaredKeys {
		keys = append(keys, info.info(name))
	}
	slices.SortFunc(keys, func(a, b KeyInfo) int { return strings.Compare(a.Name, b.Name) })
	return keys
}

// Switch is the key of a failpoint that makes code take an alternate branch. A switch is either on
// or off and carries no value.
type Switch struct {
	name string
}

// NewSwitch returns the key for the named switch. The name must be non-empty and can only be
// declared once; NewSwitch panics on an empty or duplicate name so that zero-value keys are always
// invalid and two failpoints cannot share a name by accident. The description says where the
// failpoint fires and what tests use it for, and is required so that every declared key can be
// reported. Rules can fire a key at random unless it is declared NoChaos.
func NewSwitch(name, description string, opts ...KeyOption) Switch {
	if name == "" {
		//nolint:forbidigo // an empty key name is a programming error
		panic("failpoint: empty key name")
	}
	if strings.Contains(name, "*") {
		//nolint:forbidigo // a name with a wildcard cannot be named exactly by a rule
		panic(fmt.Sprintf("failpoint: key %q contains \"*\", which a rule reads as a pattern", name))
	}
	if description == "" {
		//nolint:forbidigo // an undocumented key is a programming error
		panic(fmt.Sprintf("failpoint: key %q has no description", name))
	}
	keysMu.Lock()
	defer keysMu.Unlock()
	if _, ok := declaredKeys[name]; ok {
		//nolint:forbidigo // duplicate key is a programming error
		panic(fmt.Sprintf("failpoint: duplicate key %q", name))
	}
	info := keyInfo{description: description}
	for _, opt := range opts {
		opt(&info)
	}
	declaredKeys[name] = info
	return Switch{name: name}
}

// Name returns the failpoint name.
func (k Switch) Name() string {
	return k.name
}

// Description says where the failpoint fires and what tests use it for, as given to NewSwitch. It
// is empty for an undeclared key.
func (k Switch) Description() string {
	keysMu.Lock()
	defer keysMu.Unlock()
	return declaredKeys[k.name].description
}

func (k Switch) String() string {
	return k.name
}

// Trip reports whether the switch is on for the scope. Among the failpoints registered for the key,
// the one whose matcher matches the scope applies; one without a matcher applies when no other
// matches. A failpoint that applies decides, even when it is off. Otherwise the first rule that
// matches the key and the scope decides; see Registry.SetRules.
//
// A nil Registry has no failpoints and no rules. A registry records that the key was executed, see
// Registry.NeverExecuted.
func (k Switch) Trip(registry *Registry, scope ...ScopeValue) bool {
	if registry == nil {
		return false
	}
	registry.markExecuted(k.name)
	return registry.trip(k.name, scope)
}
