package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ateleris/pgbranch/pkg/storage"
)

func TestProtectedBranches(t *testing.T) {
	b := newBrancherWithBranches(t, "main", "main", "gone", "prod-copy")
	b.Metadata.Root = t.TempDir()
	require.NoError(t, Initialize(b.Metadata.Root, b.Config))

	require.NoError(t, b.SetProtected("prod-copy", true))
	assert.ErrorIs(t, b.SetProtected("nope", true), ErrBranchNotFound)

	saved, err := storage.LoadMetadata(b.Metadata.Root)
	require.NoError(t, err)
	assert.True(t, saved.Branches["prod-copy"].Protected)

	assert.Equal(t, []string{"gone"}, b.GoneBranches([]string{"main"}))

	err = b.DeleteBranch(context.Background(), "prod-copy", false)
	assert.ErrorIs(t, err, ErrProtectedBranch)
	assert.NotContains(t, err.Error(), "--")

	deleted, errs := b.PruneBranches(context.Background(), []string{"prod-copy", "main"})
	assert.Empty(t, deleted)
	require.Len(t, errs, 2)
	assert.ErrorIs(t, errs[0], ErrProtectedBranch)
	assert.ErrorIs(t, errs[1], ErrCurrentBranch)

	require.NoError(t, b.SetProtected("prod-copy", false))
	assert.Equal(t, []string{"gone", "prod-copy"}, b.GoneBranches([]string{"main"}))
}

func TestSetSizesOnlyFillsUnknown(t *testing.T) {
	b := newBrancherWithBranches(t, "main", "main")
	b.Metadata.Root = t.TempDir()
	require.NoError(t, Initialize(b.Metadata.Root, b.Config))
	b.Metadata.Branches["x"] = &storage.Branch{
		Name:      "x",
		Snapshots: map[string]string{"a": "a_x", "b": "b_x"},
		Sizes:     map[string]int64{"a": 1},
	}

	require.NoError(t, b.SetSizes(map[string]int64{"a_x": 99, "b_x": 2}))
	assert.Equal(t, map[string]int64{"a": 1, "b": 2}, b.Metadata.Branches["x"].Sizes)
}
