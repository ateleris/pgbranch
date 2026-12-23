package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"

	"github.com/ateleris/pgbranch/internal/selfupdate"
)

var (
	selfUpdateCheck  bool
	selfUpdateSource = selfupdate.DefaultSource()
	selfUpdateTarget = executable
)

var selfUpdateCmd = &cobra.Command{
	Use:   "self-update",
	Short: "Update pgbranch itself to the latest release",
	Long: `Download the latest pgbranch release from GitHub, verify its checksum and
replace the running binary with it.

Examples:
  pgbranch self-update          # Install the latest release
  pgbranch self-update --check  # Only show whether there is a newer release`,
	Args: cobra.NoArgs,
	RunE: runSelfUpdate,
}

func init() {
	selfUpdateCmd.Flags().BoolVar(&selfUpdateCheck, "check", false, "Only show whether there is a newer release")
	rootCmd.AddCommand(selfUpdateCmd)
}

func runSelfUpdate(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()

	latest, err := selfUpdateSource.Latest(ctx)
	if err != nil {
		return err
	}

	current := strings.TrimPrefix(resolvedVersion(), "v")
	if !semver.IsValid("v" + current) {
		return fmt.Errorf("this is a development build (%s), the latest release is %s: %s", current, latest, selfupdate.ReleasesURL)
	}

	switch semver.Compare("v"+current, "v"+latest) {
	case 0:
		_, _ = fmt.Fprintf(out, "%s pgbranch %s is the latest release.\n", green("✓"), current)
		return nil
	case 1:
		_, _ = fmt.Fprintf(out, "%s pgbranch %s is newer than the latest release %s.\n", green("✓"), current, latest)
		return nil
	}

	if selfUpdateCheck {
		_, _ = fmt.Fprintf(out, "%s pgbranch %s is available, you have %s. Run 'pgbranch self-update' to install it.\n", yellow("!"), latest, current)
		return nil
	}

	target, err := selfUpdateTarget()
	if err != nil {
		return fmt.Errorf("failed to locate the pgbranch binary: %w", err)
	}

	_, _ = fmt.Fprintf(out, "%s Downloading pgbranch %s...\n", yellow("→"), latest)
	binary, err := selfUpdateSource.Download(ctx, latest)
	if err != nil {
		return err
	}
	if err := selfupdate.Replace(target, binary); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("no permission to replace %s: %w", target, err)
		}
		return fmt.Errorf("failed to replace %s: %w", target, err)
	}

	_, _ = fmt.Fprintf(out, "%s Updated %s from %s to %s\n", green("✓"), target, current, latest)
	return nil
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
