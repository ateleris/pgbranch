package cli

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/ateleris/pgbranch/pkg/config"
)

const (
	logFileName = "pgbranch.log"
	maxLogSize  = 5 << 20
)

var (
	logger    = slog.New(slog.DiscardHandler)
	logFile   *os.File
	logStart  time.Time
	logAction string
)

func logPath(dir string) string {
	return filepath.Join(config.RootDir(dir), logFileName)
}

// startLog begins logging action to the log file of the workspace in dir. A
// log that cannot be opened is skipped: it must never fail the command.
func startLog(dir, action string) {
	if logFile != nil {
		return
	}

	path := logPath(dir)
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		_ = os.Rename(path, path+".1")
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}

	logFile = f
	logStart = time.Now()
	logAction = action
	logger = slog.New(slog.NewTextHandler(f, nil)).With("pid", os.Getpid())
	logger.Info("start", "cmd", action, "version", resolvedVersion())
}

// finishLog records the outcome of the action passed to startLog. It does
// nothing if no log was started or it was already finished.
func finishLog(err error) {
	if logFile == nil {
		return
	}

	duration := time.Since(logStart).Round(time.Millisecond)
	if err != nil {
		logger.Error("failed", "cmd", logAction, "duration", duration, "err", err)
	} else {
		logger.Info("done", "cmd", logAction, "duration", duration)
	}

	_ = logFile.Close()
	logFile = nil
	logger = slog.New(slog.DiscardHandler)
}

func commandLine(cmd *cobra.Command, args []string) string {
	parts := append([]string{cmd.CommandPath()}, args...)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		parts = append(parts, "--"+f.Name+"="+f.Value.String())
	})
	return strings.Join(parts, " ")
}
