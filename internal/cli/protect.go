package cli

import (
	"fmt"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var protectCmd = &cobra.Command{
	Use:   "protect <branch>...",
	Short: "Protect branches from prune and delete",
	Long: `Protect branches so that 'pgbranch prune' skips them and
'pgbranch delete' refuses to delete them without --force.

Branches created with 'pgbranch restore' are protected automatically.

Example:
  pgbranch protect prod-copy`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setProtected(cmd, args, true)
	},
}

var unprotectCmd = &cobra.Command{
	Use:   "unprotect <branch>...",
	Short: "Remove the protection from branches",
	Long: `Remove the protection set by 'pgbranch protect' or 'pgbranch restore'.

Example:
  pgbranch unprotect prod-copy`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setProtected(cmd, args, false)
	},
}

func init() {
	rootCmd.AddCommand(protectCmd)
	rootCmd.AddCommand(unprotectCmd)
}

func setProtected(cmd *cobra.Command, names []string, protected bool) error {
	brancher, release, err := openLocked(cmd, names)
	if err != nil {
		return err
	}
	defer release()

	green := color.New(color.FgGreen).SprintFunc()
	verb := "Protected"
	if !protected {
		verb = "Unprotected"
	}

	for _, name := range names {
		if err := brancher.SetProtected(name, protected); err != nil {
			return err
		}
		fmt.Printf("%s %s branch '%s'\n", green("✓"), verb, name)
	}
	return nil
}
