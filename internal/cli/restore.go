package cli

import (
	"fmt"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/ateleris/pgbranch/pkg/core"
)

func newRestoreCmd() *cobra.Command {
	var (
		database string
		from     string
		jobs     int
		checkout bool
	)

	cmd := &cobra.Command{
		Use:   "restore <branch> <dump-file>",
		Short: "Create a branch from a pg_dump file",
		Long: `Create a new branch whose snapshot is restored from a pg_dump archive
(custom, tar or directory format -- anything pg_restore accepts).

The dump is restored for one database (--database, or the only configured
one). Other configured databases are cloned from the working databases,
or from another branch's snapshots with --from. Dumps containing the
timescaledb extension are restored at the timescaledb version they were
made with, which the server must provide.

The new branch is protected: prune skips it, and deleting it needs --force.
Use 'pgbranch unprotect' to change that.

Examples:
  pgbranch restore prod-copy dump.tar
  pgbranch restore prod-copy dump.tar -d myapp --from main
  pgbranch restore prod-copy dump.pgc -j 4 --checkout`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, path := args[0], args[1]

			brancher, release, err := openLocked(cmd, args)
			if err != nil {
				return err
			}
			defer release()

			if database == "" {
				names := brancher.Config.DatabaseNames()
				if len(names) != 1 {
					return fmt.Errorf("multiple databases configured (%v): choose one with --database", names)
				}
				database = names[0]
			}

			yellow := color.New(color.FgYellow).SprintFunc()
			fmt.Printf("%s Restoring '%s' into database '%s' of new branch '%s'...\n", yellow("→"), path, database, name)

			dump := core.DumpSource{Database: database, Path: path, Jobs: jobs}
			if err := brancher.CreateBranchFromDump(cmd.Context(), name, from, dump); err != nil {
				return err
			}

			green := color.New(color.FgGreen).SprintFunc()
			fmt.Printf("%s Created branch '%s' (protected from prune)\n", green("✓"), name)

			if !checkout {
				return nil
			}

			if current := brancher.CurrentBranch(); current != "" {
				fmt.Printf("%s Saving branch '%s'...\n", yellow("→"), current)
			}
			fmt.Printf("%s Switching to branch '%s'...\n", yellow("→"), name)

			if err := brancher.Checkout(cmd.Context(), name); err != nil {
				return err
			}
			fmt.Printf("%s Switched to branch '%s'\n", green("✓"), name)

			return nil
		},
	}

	cmd.Flags().StringVarP(&database, "database", "d", "", "Database the dump belongs to (default: the only configured database)")
	cmd.Flags().StringVar(&from, "from", "", "Clone the other databases from this branch's snapshots instead of the working databases")
	cmd.Flags().IntVarP(&jobs, "jobs", "j", 1, "Parallel pg_restore jobs (custom and directory formats only)")
	cmd.Flags().BoolVarP(&checkout, "checkout", "c", false, "Switch to the new branch after restoring")

	return cmd
}
