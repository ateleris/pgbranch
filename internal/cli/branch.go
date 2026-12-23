package cli

import (
	"errors"
	"fmt"
	"os"
	"unicode/utf8"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/ateleris/pgbranch/pkg/core"
)

var (
	branchFrom string
	branchSize bool
)

var branchCmd = &cobra.Command{
	Use:   "branch [name]",
	Short: "List or create branches",
	Long: `List all branches or create a new branch.

Without arguments, lists all branches with the disk space their snapshots
use. Sizes are recorded when a snapshot is written; --size measures the ones
that are not known yet, which can take a while.
With a name argument, creates a new branch from the current database state,
or from another branch's snapshot with --from.

Examples:
  pgbranch branch                    # List all branches
  pgbranch branch --size             # List all branches, measuring unknown sizes
  pgbranch branch main               # Create branch 'main' from working state
  pgbranch branch feature-x --from main # Create 'feature-x' from 'main'`,
	Args: cobra.MaximumNArgs(1),
	RunE: runBranch,
}

func init() {
	branchCmd.Flags().StringVar(&branchFrom, "from", "", "Create the branch from another branch's snapshot instead of the working database")
	branchCmd.Flags().BoolVar(&branchSize, "size", false, "When listing, measure snapshots whose size is not known yet")
}

func runBranch(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return createBranch(cmd, args)
	}

	brancher, err := openBrancher()
	if err != nil {
		return err
	}
	if branchSize {
		if brancher, err = measureSizes(cmd, brancher); err != nil {
			return err
		}
	}
	return listBranches(brancher)
}

// measureSizes measures without holding the lock, so that a slow server does
// not block a git hook in the meantime.
func measureSizes(cmd *cobra.Command, brancher *core.Brancher) (*core.Brancher, error) {
	fmt.Fprintln(os.Stderr, "Measuring snapshots...")
	sizes, measureErr := brancher.MeasureSizes(cmd.Context())
	if measureErr != nil {
		fmt.Fprintf(os.Stderr, "Some snapshots could not be measured: %v\n", measureErr)
	}
	if err := cmd.Context().Err(); err != nil {
		return nil, err
	}
	if len(sizes) == 0 {
		return brancher, nil
	}

	brancher, release, err := openLocked(cmd, nil)
	if err != nil {
		return nil, errors.Join(errors.New("could not save the measured sizes"), err)
	}
	defer release()

	return brancher, brancher.SetSizes(sizes)
}

func listBranches(b *core.Brancher) error {
	branches := b.ListBranches()

	if len(branches) == 0 {
		fmt.Println("No branches yet. Create one with: pgbranch branch <name>")
		return nil
	}

	green := color.New(color.FgGreen).SprintFunc()
	dim := color.New(color.Faint).SprintFunc()

	width := 0
	for _, info := range branches {
		width = max(width, utf8.RuneCountInString(info.Name))
	}

	var total int64
	unknown := 0
	for _, info := range branches {
		marker, name := " ", fmt.Sprintf("%-*s", width, info.Name)
		if info.IsCurrent {
			marker, name = "*", green(name)
		}

		label := "?"
		if size, ok := info.Branch.Size(); ok {
			total += size
			label = formatSize(size)
		} else {
			unknown++
		}

		line := fmt.Sprintf("%s %s  %10s", marker, name, label)
		if info.Branch.Protected {
			line += "  " + dim("protected")
		}
		fmt.Println(line)
	}

	if unknown < len(branches) {
		fmt.Printf("\nTotal: %s in %d branch(es)\n", formatSize(total), len(branches)-unknown)
	} else {
		fmt.Println()
	}
	if unknown > 0 {
		fmt.Printf("Size unknown for %d branch(es): run 'pgbranch branch --size' to measure them.\n", unknown)
	}

	return nil
}

func createBranch(cmd *cobra.Command, args []string) error {
	b, release, err := openLocked(cmd, args)
	if err != nil {
		return err
	}
	defer release()

	name := args[0]
	if err := b.CreateBranch(cmd.Context(), name, branchFrom); err != nil {
		return err
	}

	green := color.New(color.FgGreen).SprintFunc()
	fmt.Printf("%s Created branch '%s'\n", green("✓"), name)

	return nil
}
