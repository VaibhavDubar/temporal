// Package failpointscope holds what the server adds to the generic failpoint package: the
// dimensions along which its failpoints are scoped.
package failpointscope

import (
	"context"

	"go.temporal.io/server/common/namespace"
	"go.temporal.io/testx/failpoint"
	"go.uber.org/fx"
)

// The namespace of an execution, which a failpoint can match by ID or by name.
var (
	NamespaceID = failpoint.NewDimension("namespaceID")
	Namespace   = failpoint.NewDimension("namespace")
)

// RuleDimensions are the dimensions a failpoint rule's scope can name. "namespace" limits a rule to
// executions in the namespace with that name. Call sites report it by name or, if they know only
// the ID, through the namespace cache.
var RuleDimensions = map[string]failpoint.Dimension{"namespace": Namespace}

// Scope returns the scope of an execution in a namespace. A call site that doesn't know the ID or
// the name passes it empty, and the scope leaves it out.
func Scope(id namespace.ID, name namespace.Name) failpoint.Scope {
	scope := make(failpoint.Scope, 0, 2)
	if id != "" {
		scope = append(scope, NamespaceID.Is(id))
	}
	if name != "" {
		scope = append(scope, Namespace.Is(name))
	}
	return scope
}

// CompleteScope returns a hook for failpoint.Registry.AddScopeCompleter that adds the name of the
// namespace to a scope that has only its ID, and the ID to a scope that has only the name. It reads
// the in-memory state of the namespace registry and never reads through to persistence, because the
// failpoints run inside persistence calls and in hot paths. A namespace that the registry doesn't
// have in memory is not completed.
func CompleteScope(registry namespace.Registry) func(failpoint.Scope) failpoint.Scope {
	return func(scope failpoint.Scope) failpoint.Scope {
		var id, name string
		for _, v := range scope {
			switch v.Dimension() {
			case NamespaceID:
				id = v.Value()
			case Namespace:
				name = v.Value()
			default:
			}
		}
		switch {
		case id != "" && name == "":
			if n, ok := namespace.CachedName(registry, namespace.ID(id)); ok {
				scope = append(scope, Namespace.Is(n))
			}
		case id == "" && name != "":
			if i, ok := namespace.CachedID(registry, namespace.Name(name)); ok {
				scope = append(scope, NamespaceID.Is(i))
			}
		default:
		}
		return scope
	}
}

// Module adds CompleteScope, with the namespace registry of the service, to the scope completers of
// the failpoint registry, if the server has one, when the service starts, and removes it when the
// service stops, so a service that stops doesn't take the completer of another with it. It belongs
// in the graph of each service right after the lifecycle hook of its namespace registry, which
// then starts the registry before the completer reads it; resource.Module does that.
var Module = fx.Invoke(func(lc fx.Lifecycle, failpoints *failpoint.Registry, namespaces namespace.Registry) {
	if failpoints == nil {
		return
	}
	var remove func()
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			remove = failpoints.AddScopeCompleter(CompleteScope(namespaces))
			return nil
		},
		OnStop: func(context.Context) error {
			if remove != nil {
				remove()
			}
			return nil
		},
	})
})
