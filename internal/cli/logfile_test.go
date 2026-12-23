package cli

import (
	"errors"
	"os"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogFile(t *testing.T) {
	dir := t.TempDir()
	initPgbranch(t, dir)

	startLog(dir, "pgbranch checkout main")
	logger.Info("clone database", "from", "a", "to", "b")
	finishLog(errors.New("boom"))
	finishLog(nil)
	logger.Info("not logged")

	data, err := os.ReadFile(logPath(dir))
	require.NoError(t, err)
	log := string(data)
	assert.Contains(t, log, `msg=start`)
	assert.Contains(t, log, `cmd="pgbranch checkout main"`)
	assert.Contains(t, log, `msg="clone database"`)
	assert.Contains(t, log, `level=ERROR msg=failed`)
	assert.Contains(t, log, `err=boom`)
	assert.NotContains(t, log, `msg=done`)
	assert.NotContains(t, log, `not logged`)
}

func TestLogFileRotates(t *testing.T) {
	dir := t.TempDir()
	initPgbranch(t, dir)
	require.NoError(t, os.WriteFile(logPath(dir), make([]byte, maxLogSize+1), 0o600))

	startLog(dir, "pgbranch update")
	finishLog(nil)

	old, err := os.Stat(logPath(dir) + ".1")
	require.NoError(t, err)
	assert.EqualValues(t, maxLogSize+1, old.Size())
	current, err := os.Stat(logPath(dir))
	require.NoError(t, err)
	assert.Less(t, current.Size(), int64(1000))
}

func TestLogFileIsOptional(t *testing.T) {
	startLog(t.TempDir(), "pgbranch update")
	assert.Nil(t, logFile)
	finishLog(nil)
}

func TestCommandLine(t *testing.T) {
	cmd := &cobra.Command{Use: "branch"}
	cmd.Flags().String("from", "", "")
	cmd.Flags().Bool("unused", false, "")
	require.NoError(t, cmd.ParseFlags([]string{"--from", "main"}))
	assert.Equal(t, "branch feature --from=main", commandLine(cmd, []string{"feature"}))
}
