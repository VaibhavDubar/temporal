package namespace_test

import (
	"errors"
	"testing"

	persistencespb "go.temporal.io/server/api/persistence/v1"
	"go.temporal.io/server/common/namespace"
	"go.temporal.io/server/common/testing/parallelsuite"
	"go.uber.org/mock/gomock"
)

type cachedIDSuite struct {
	parallelsuite.Suite[*cachedIDSuite]
}

func TestCachedIDSuite(t *testing.T) {
	parallelsuite.Run(t, &cachedIDSuite{})
}

func (s *cachedIDSuite) TestCachedID() {
	registry := namespace.NewMockRegistry(gomock.NewController(s.T()))
	known := namespace.NewLocalNamespaceForTest(&persistencespb.NamespaceInfo{Id: "known-id", Name: "known"}, nil, "")
	// Both lookups must not read through to persistence.
	registry.EXPECT().
		GetNamespaceWithOptions(namespace.Name("known"), namespace.GetNamespaceOptions{DisableReadthrough: true}).
		Return(known, nil)
	registry.EXPECT().
		GetNamespaceWithOptions(namespace.Name("unknown"), namespace.GetNamespaceOptions{DisableReadthrough: true}).
		Return(nil, errors.New("not found"))

	id, ok := namespace.CachedID(registry, "known")
	s.True(ok)
	s.Equal(namespace.ID("known-id"), id)

	id, ok = namespace.CachedID(registry, "unknown")
	s.False(ok)
	s.Empty(id)
}

func (s *cachedIDSuite) TestCachedName() {
	registry := namespace.NewMockRegistry(gomock.NewController(s.T()))
	known := namespace.NewLocalNamespaceForTest(&persistencespb.NamespaceInfo{Id: "known-id", Name: "known"}, nil, "")
	// Both lookups must not read through to persistence.
	registry.EXPECT().
		GetNamespaceByIDWithOptions(namespace.ID("known-id"), namespace.GetNamespaceOptions{DisableReadthrough: true}).
		Return(known, nil)
	registry.EXPECT().
		GetNamespaceByIDWithOptions(namespace.ID("unknown-id"), namespace.GetNamespaceOptions{DisableReadthrough: true}).
		Return(nil, errors.New("not found"))

	name, ok := namespace.CachedName(registry, "known-id")
	s.True(ok)
	s.Equal(namespace.Name("known"), name)

	name, ok = namespace.CachedName(registry, "unknown-id")
	s.False(ok)
	s.Empty(name)
}
