package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/ateleris/pgbranch/pkg/core"
)

var (
	orphansDrop  bool
	orphansForce bool
)

var orphansCmd = &cobra.Command{
	Use:   "orphans",
	Short: "Find leftover databases that belong to no branch",
	Long: `Find snapshot and temporary databases on the server that belong to no
branch, e.g. because pgbranch was killed halfway through an operation.

Nothing is dropped unless --drop is given. If another workspace (such as a
second clone of the repository) manages a database of the same name on the
same server, its snapshots are listed too: check before dropping.

Example:
  pgbranch orphans
  pgbranch orphans --drop`,
	Args: cobra.NoArgs,
	RunE: runOrphans,
}

func init() {
	orphansCmd.Flags().BoolVar(&orphansDrop, "drop", false, "Drop the databases found, after confirmation")
	orphansCmd.Flags().BoolVarP(&orphansForce, "yes", "y", false, "With --drop, skip the confirmation prompt")
	rootCmd.AddCommand(orphansCmd)
}

func runOrphans(cmd *cobra.Command, args []string) error {
	orphans, err := findOrphans(cmd, args)
	if err != nil {
		return err
	}

	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()

	if len(orphans) == 0 {
		fmt.Printf("%s No orphan databases found.\n", green("✓"))
		return nil
	}

	fmt.Printf("%s Found %d database(s) that belong to no branch:\n\n", yellow("!"), len(orphans))
	for _, orphan := range orphans {
		fmt.Printf("  %-63s  %10s\n", orphan.name, orphan.size)
	}
	fmt.Println()

	if !orphansDrop {
		fmt.Println("They may belong to another workspace on this server. To drop them, run 'pgbranch orphans --drop'.")
		return nil
	}

	if !orphansForce {
		red := color.New(color.FgRed, color.Bold).SprintFunc()
		fmt.Printf("%s This will permanently drop them, including any that belong to another workspace.\n", red("!"))
		if !confirm(cmd.Context(), "Continue?") {
			fmt.Println("Aborted.")
			return nil
		}
	}

	brancher, release, err := openLocked(cmd, args)
	if err != nil {
		return err
	}
	defer release()

	current, err := brancher.OrphanDatabases(cmd.Context())
	if err != nil {
		return err
	}

	var errs []error
	for _, orphan := range orphans {
		if !slices.Contains(current, orphan.name) {
			continue
		}
		if err := brancher.Client.DropDatabaseByName(cmd.Context(), orphan.name); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", orphan.name, err))
			continue
		}
		fmt.Printf("%s Dropped %s\n", green("✓"), orphan.name)
	}
	return errors.Join(errs...)
}

type orphanDatabase struct {
	name string
	size string
}

// findOrphans holds the lock while listing, since a snapshot that is still
// being created would otherwise look like an orphan.
func findOrphans(cmd *cobra.Command, args []string) ([]orphanDatabase, error) {
	l, err := acquireLock()
	if err != nil {
		return nil, err
	}
	defer func() { _ = l.Release() }()

	brancher, err := openBrancher()
	if err != nil {
		return nil, err
	}
	names, err := brancher.OrphanDatabases(cmd.Context())
	if err != nil {
		return nil, err
	}
	return describeOrphans(cmd, brancher, names), nil
}

func describeOrphans(cmd *cobra.Command, brancher *core.Brancher, names []string) []orphanDatabase {
	orphans := make([]orphanDatabase, len(names))
	for i, name := range names {
		orphans[i] = orphanDatabase{name: name, size: "?"}
		if size, err := brancher.Client.Size(cmd.Context(), name); err == nil {
			orphans[i].size = formatSize(size)
		}
	}
	return orphans
}
