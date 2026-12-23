package storage

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotNameAvoidsCollisions(t *testing.T) {
	meta := NewMetadata("")
	first := meta.SnapshotName("app", "fix/login")
	assert.Equal(t, "app_pgbranch_fix_login", first)
	meta.AddBranch("fix/login", "", map[string]string{"app": first})

	second := meta.SnapshotName("app", "fix-login")
	assert.Regexp(t, `^app_pgbranch_fix_login_[0-9a-f]{6}$`, second)

	assert.Equal(t, first, meta.SnapshotName("app", "fix/login"), "a branch does not collide with itself")
	assert.Equal(t, "other_pgbranch_fix_login", meta.SnapshotName("other", "fix-login"))
}

func TestHashedSnapshotDBNameFitsLimit(t *testing.T) {
	name := hashedSnapshotDBName("a-rather-long-database-name", "and/an-even-longer-branch-name-on-top-of-that")
	assert.Len(t, name, maxDBNameLen)
}

func TestBranchSize(t *testing.T) {
	b := &Branch{Snapshots: map[string]string{"a": "a1", "b": "b1"}}
	_, ok := b.Size()
	assert.False(t, ok)

	b.Sizes = map[string]int64{"a": 10}
	_, ok = b.Size()
	assert.False(t, ok, "size is unknown until every snapshot is measured")

	b.Sizes["b"] = 5
	size, ok := b.Size()
	assert.True(t, ok)
	assert.EqualValues(t, 15, size)
}

func TestGetStaleBranchesExcludesProtected(t *testing.T) {
	meta := NewMetadata("")
	branch := meta.AddBranch("prod-copy", "main", nil)
	branch.CreatedAt = branch.CreatedAt.AddDate(0, 0, -30)
	assert.Len(t, meta.GetStaleBranches(7), 1)

	branch.Protected = true
	assert.Empty(t, meta.GetStaleBranches(7))
}

func TestSaveReplacesFile(t *testing.T) {
	dir := newTestWorkspace(t)
	meta := NewMetadata(dir)
	require.NoError(t, meta.Save())
	meta.AddBranch("prod-copy", "", nil).Protected = true
	require.NoError(t, meta.Save())

	loaded, err := LoadMetadata(dir)
	require.NoError(t, err)
	assert.True(t, loaded.Branches["prod-copy"].Protected)

	_, err = os.Stat(MetadataPath(dir) + ".tmp")
	assert.ErrorIs(t, err, os.ErrNotExist)
}
