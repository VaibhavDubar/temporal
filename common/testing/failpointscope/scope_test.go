package failpointscope_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	persistencespb "go.temporal.io/server/api/persistence/v1"
	"go.temporal.io/server/common/namespace"
	"go.temporal.io/server/common/namespace/nsregistry"
	"go.temporal.io/server/common/testing/failpointscope"
	"go.temporal.io/testx/failpoint"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/mock/gomock"
)

func TestScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   namespace.ID
		ns   namespace.Name
		want failpoint.Scope
	}{
		{name: "both", id: "id-1", ns: "ns-1", want: failpoint.Scope{
			failpointscope.NamespaceID.Is("id-1"), failpointscope.Namespace.Is("ns-1")}},
		{name: "ID only", id: "id-1", want: failpoint.Scope{failpointscope.NamespaceID.Is("id-1")}},
		{name: "name only", ns: "ns-1", want: failpoint.Scope{failpointscope.Namespace.Is("ns-1")}},
		{name: "neither", want: failpoint.Scope{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, failpointscope.Scope(tc.id, tc.ns))
		})
	}
}

func TestCompleteScope(t *testing.T) {
	known := namespace.NewLocalNamespaceForTest(&persistencespb.NamespaceInfo{Id: "id-1", Name: "ns-1"}, nil, "")
	noReadthrough := namespace.GetNamespaceOptions{DisableReadthrough: true}
	registry := namespace.NewMockRegistry(gomock.NewController(t))
	registry.EXPECT().GetNamespaceByIDWithOptions(namespace.ID("id-1"), noReadthrough).Return(known, nil).AnyTimes()
	registry.EXPECT().GetNamespaceWithOptions(namespace.Name("ns-1"), noReadthrough).Return(known, nil).AnyTimes()
	registry.EXPECT().GetNamespaceByIDWithOptions(namespace.ID("id-2"), noReadthrough).Return(nil, errors.New("not cached")).AnyTimes()
	complete := failpointscope.CompleteScope(registry)

	idOnly := failpoint.Scope{failpointscope.NamespaceID.Is("id-1")}
	require.Equal(t, append(slices.Clone(idOnly), failpointscope.Namespace.Is("ns-1")), complete(slices.Clone(idOnly)), "adds the name")
	nameOnly := failpoint.Scope{failpointscope.Namespace.Is("ns-1")}
	require.Equal(t, append(slices.Clone(nameOnly), failpointscope.NamespaceID.Is("id-1")), complete(slices.Clone(nameOnly)), "adds the ID")
	unknown := failpoint.Scope{failpointscope.NamespaceID.Is("id-2")}
	require.Equal(t, unknown, complete(slices.Clone(unknown)), "a namespace that is not cached stays as it is")
	full := failpointscope.Scope("id-1", "ns-1")
	require.Equal(t, full, complete(slices.Clone(full)))
}

func TestModuleCompletesWhileTheServiceRuns(t *testing.T) {
	known := namespace.NewLocalNamespaceForTest(&persistencespb.NamespaceInfo{Id: "id-1", Name: "ns-1"}, nil, "")
	var started atomic.Bool
	registry := namespace.NewMockRegistry(gomock.NewController(t))
	registry.EXPECT().Start().Do(func() { started.Store(true) })
	registry.EXPECT().Stop().AnyTimes()
	registry.EXPECT().GetNamespaceByIDWithOptions(namespace.ID("id-1"), gomock.Any()).DoAndReturn(
		func(namespace.ID, namespace.GetNamespaceOptions) (*namespace.Namespace, error) {
			require.True(t, started.Load(), "the completer reads the namespace registry before it started")
			return known, nil
		}).AnyTimes()
	failpoints := failpoint.NewRegistry()
	key := failpoint.NewSwitch("failpointscope.module", "test key")
	fp := failpoint.New(key)
	fp.On()
	failpoints.Set(fp, failpointscope.Namespace.Matches("ns-1"))
	idOnly := failpointscope.Scope("id-1", "")

	app := fxtest.New(t,
		fx.Supply(failpoints, fx.Annotate(registry, fx.As(new(namespace.Registry)))),
		// The module of the namespace registry comes first, as in a service graph.
		nsregistry.RegistryLifetimeHooksModule,
		failpointscope.Module,
	)
	require.False(t, key.Trip(failpoints, idOnly...), "no completer before the service starts")
	app.RequireStart()
	require.True(t, key.Trip(failpoints, idOnly...))
	app.RequireStop()
	require.False(t, key.Trip(failpoints, idOnly...), "the completer is removed when the service stops")
}
