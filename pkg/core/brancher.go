// Package core provides the main business logic for pgbranch,
// implementing database branching operations using PostgreSQL template databases.
package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/ateleris/pgbranch/pkg/config"
	"github.com/ateleris/pgbranch/pkg/postgres"
	"github.com/ateleris/pgbranch/pkg/storage"
)

// Errors returned by Brancher operations. Callers should test for them with
// errors.Is rather than matching on message text.
var (
	// ErrBranchNotFound is returned when the named branch does not exist.
	ErrBranchNotFound = errors.New("branch does not exist")
	// ErrBranchExists is returned when creating a branch whose name is taken.
	ErrBranchExists = errors.New("branch already exists")
	// ErrCurrentBranch is returned when deleting the checked out branch
	// without forcing.
	ErrCurrentBranch = errors.New("cannot delete the current branch")
	// ErrProtectedBranch is returned when deleting a protected branch
	// without forcing.
	ErrProtectedBranch = errors.New("cannot delete a protected branch")
)

// BranchError reports a failed operation on a named branch. Test the cause
// with errors.Is against the sentinels above, or recover the branch name with
// errors.As:
//
//	var be *core.BranchError
//	if errors.As(err, &be) { log.Println(be.Name) }
//
// The message deliberately carries no guidance about command line flags, so
// that a caller embedding pgbranch is not told to "use --force".
type BranchError struct {
	// Name is the branch the operation was attempted on.
	Name string
	// Err is the sentinel describing what went wrong.
	Err error

	msg string
}

func (e *BranchError) Error() string { return e.msg }

func (e *BranchError) Unwrap() error { return e.Err }

func branchNotFound(name string) error {
	return &BranchError{
		Name: name,
		Err:  ErrBranchNotFound,
		msg:  fmt.Sprintf("branch '%s' does not exist", name),
	}
}

func branchExists(name string) error {
	return &BranchError{
		Name: name,
		Err:  ErrBranchExists,
		msg:  fmt.Sprintf("branch '%s' already exists", name),
	}
}

func currentBranchError(name string) error {
	return &BranchError{
		Name: name,
		Err:  ErrCurrentBranch,
		msg:  fmt.Sprintf("cannot delete the current branch '%s'", name),
	}
}

func protectedBranchError(name string) error {
	return &BranchError{
		Name: name,
		Err:  ErrProtectedBranch,
		msg:  fmt.Sprintf("cannot delete the protected branch '%s'", name),
	}
}

// Brancher manages database branches, coordinating between the PostgreSQL
// client, configuration, and metadata storage.
type Brancher struct {
	Config   *config.Config
	Metadata *storage.Metadata
	Client   *postgres.Client
}

// Open creates a Brancher by loading the configuration and metadata from the
// given workspace directory. Returns an error wrapping config.ErrNotInitialized
// if pgbranch has not been initialized there.
func Open(dir string) (*Brancher, error) {
	if !config.IsInitialized(dir) {
		return nil, fmt.Errorf("%w in %s", config.ErrNotInitialized, dir)
	}

	cfg, err := config.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	meta, err := storage.LoadMetadata(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load metadata: %w", err)
	}

	return New(cfg, meta), nil
}

// New creates a Brancher from an in-memory configuration and metadata set,
// without touching the filesystem. Persisting operations use cfg.Root and
// meta.Root, so both must be set for Save to succeed. cfg is normalized
// (migrating a legacy single-database config) and meta's legacy snapshot
// field is migrated to the per-database Snapshots map.
func New(cfg *config.Config, meta *storage.Metadata) *Brancher {
	cfg.Normalize()
	meta.MigrateSnapshots(cfg.PrimaryDatabase())
	return &Brancher{
		Config:   cfg,
		Metadata: meta,
		Client:   postgres.NewClient(cfg),
	}
}

// Initialize sets up pgbranch in the given workspace directory using cfg for
// the database connection settings. Fields left empty on cfg fall back to the
// values from config.DefaultConfig.
func Initialize(dir string, cfg *config.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is required")
	}

	if err := config.EnsureDir(config.RootDir(dir)); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	stored := config.DefaultConfig()
	stored.Root = dir
	stored.Databases = cfg.Databases
	stored.Database = cfg.Database
	if cfg.Host != "" {
		stored.Host = cfg.Host
	}
	if cfg.Port != 0 {
		stored.Port = cfg.Port
	}
	if cfg.User != "" {
		stored.User = cfg.User
	}
	stored.Password = cfg.Password
	if cfg.BaselineBranch != "" {
		stored.BaselineBranch = cfg.BaselineBranch
	}
	if cfg.NewBranchFrom != "" {
		stored.NewBranchFrom = cfg.NewBranchFrom
	}
	stored.FollowWorktrees = cfg.FollowWorktrees
	stored.Remotes = cfg.Remotes
	stored.DefaultRemote = cfg.DefaultRemote

	stored.Normalize()

	if err := stored.Validate(); err != nil {
		return err
	}

	if err := stored.Save(); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	if err := storage.NewMetadata(dir).Save(); err != nil {
		return fmt.Errorf("failed to save metadata: %w", err)
	}

	return nil
}

// parseStrategy parses a database's configured clone strategy string.
func parseStrategy(s string) (postgres.Strategy, error) {
	return postgres.ParseStrategy(s)
}

// CreateBranch creates a new branch. If from is empty, the branch is created
// from the current working databases. Otherwise it is cloned from the
// named branch's snapshots (saving that branch first if it is the current
// branch, so the clone reflects its latest state).
func (b *Brancher) CreateBranch(ctx context.Context, name, from string) error {
	return b.createBranch(ctx, name, from, nil)
}

// DumpSource describes a pg_dump archive file to restore into one database's
// snapshot when creating a branch.
type DumpSource struct {
	// Database is the configured database the dump is restored for.
	Database string
	// Path is the dump file (any format pg_restore accepts).
	Path string
	// Jobs is the number of parallel pg_restore jobs; values <= 1 restore
	// serially. Only custom and directory format dumps support it.
	Jobs int
}

// CreateBranchFromDump creates a new branch whose snapshot for
// dump.Database is restored from the dump file. Every other configured
// database is cloned as CreateBranch does: from the working databases if
// from is empty, otherwise from the named branch's snapshots. The new branch
// is protected, since it usually has no git branch and prune would otherwise
// treat it as gone.
func (b *Brancher) CreateBranchFromDump(ctx context.Context, name, from string, dump DumpSource) error {
	if !slices.Contains(b.Config.DatabaseNames(), dump.Database) {
		return fmt.Errorf("database '%s' is not configured", dump.Database)
	}
	return b.createBranch(ctx, name, from, &dump)
}

func (b *Brancher) createBranch(ctx context.Context, name, from string, dump *DumpSource) error {
	if b.Metadata.BranchExists(name) {
		return branchExists(name)
	}

	var sources map[string]string
	if from != "" {
		if from == b.Metadata.CurrentBranch {
			if err := b.UpdateBranch(ctx, from); err != nil {
				return fmt.Errorf("failed to save branch '%s': %w", from, err)
			}
		}
		fromBranch, ok := b.Metadata.GetBranch(from)
		if !ok {
			return branchNotFound(from)
		}
		sources = fromBranch.Snapshots
	}

	snapshots := make(map[string]string, len(b.Config.Databases))
	var created []string

	rollback := func() {
		for _, snap := range created {
			b.Client.DiscardDatabase(ctx, snap)
		}
	}

	for _, db := range b.Config.Databases {
		snap := b.Metadata.SnapshotName(db.Name, name)

		if dump != nil && dump.Database == db.Name {
			if err := b.Client.RestoreDumpFile(ctx, snap, dump.Path, dump.Jobs); err != nil {
				rollback()
				return fmt.Errorf("failed to restore dump for database '%s': %w", db.Name, err)
			}
			created = append(created, snap)
			snapshots[db.Name] = snap
			continue
		}

		src := db.Name
		if sources != nil {
			s, ok := sources[db.Name]
			if !ok || s == "" {
				rollback()
				return fmt.Errorf("branch '%s' has no snapshot for database '%s'", from, db.Name)
			}
			src = s
		}

		strategy, err := parseStrategy(db.Strategy)
		if err != nil {
			rollback()
			return err
		}

		if err := b.Client.CloneDatabase(ctx, src, snap, strategy); err != nil {
			rollback()
			return fmt.Errorf("failed to create snapshot for database '%s': %w", db.Name, err)
		}

		created = append(created, snap)
		snapshots[db.Name] = snap
	}

	parent := b.Metadata.CurrentBranch
	branch := b.Metadata.AddBranch(name, parent, snapshots)
	branch.Snapshot = snapshots[b.Config.PrimaryDatabase()]
	branch.Protected = dump != nil
	for db := range snapshots {
		b.RecordSize(ctx, branch, db)
	}

	if err := b.Metadata.Save(); err != nil {
		rollback()
		return fmt.Errorf("failed to save metadata: %w", err)
	}

	return nil
}

// Checkout switches to the specified branch by replacing each working
// database with a copy of the branch's snapshot for it. The current
// branch's state is saved first. Checking out the branch that is already
// current is a no-op: replacing the working databases with their own
// (now stale, since a checkout does not auto-save) snapshot would discard
// any uncommitted work.
func (b *Brancher) Checkout(ctx context.Context, name string) error {
	branch, ok := b.Metadata.GetBranch(name)
	if !ok {
		return branchNotFound(name)
	}

	if b.Metadata.CurrentBranch == name {
		return nil
	}

	if b.Metadata.CurrentBranch != "" {
		if err := b.UpdateBranch(ctx, b.Metadata.CurrentBranch); err != nil {
			return fmt.Errorf("failed to save current branch '%s': %w", b.Metadata.CurrentBranch, err)
		}
	}

	if err := b.replaceAllDatabases(ctx, name, branch.Snapshots); err != nil {
		return err
	}

	b.Metadata.CurrentBranch = name

	if err := b.Metadata.UpdateLastCheckout(name); err != nil {
		return fmt.Errorf("failed to update last checkout time: %w", err)
	}

	if err := b.Metadata.Save(); err != nil {
		return fmt.Errorf("failed to update metadata: %w", err)
	}

	return nil
}

// replaceAllDatabases replaces every configured database's working copy
// with the given branch's snapshots, as a single logical operation:
//
//  1. It verifies every configured database has a snapshot in snapshots
//     before touching anything, so a branch missing one for even a single
//     database fails cleanly up front rather than partway through.
//  2. It builds every database's scratch clone first (Prepare --
//     non-destructive: it never touches a working database), and only
//     once every one of them has succeeded does it swap each one into
//     place (Commit). This means a failure cloning any one database's
//     snapshot never leaves any working database swapped to the new
//     branch while others are not.
//  3. If a Commit still fails (e.g. a database recreated concurrently by
//     the application under it), one or more working databases may
//     already belong to branchName while others don't, yet metadata still
//     names the old branch current. To stop the next save from
//     overwriting a snapshot with this mixed-branch data, CurrentBranch is
//     cleared and metadata is saved before returning the error, which
//     tells the caller how to recover.
func (b *Brancher) replaceAllDatabases(ctx context.Context, branchName string, snapshots map[string]string) error {
	var missing []string
	for _, db := range b.Config.Databases {
		snap, ok := snapshots[db.Name]
		if !ok || snap == "" {
			missing = append(missing, db.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("branch '%s' has no snapshot for database(s): %s", branchName, strings.Join(missing, ", "))
	}

	prepared := make([]*postgres.PreparedReplace, 0, len(b.Config.Databases))
	abortAll := func() {
		for _, p := range prepared {
			p.Abort(ctx)
		}
	}

	for _, db := range b.Config.Databases {
		strategy, err := parseStrategy(db.Strategy)
		if err != nil {
			abortAll()
			return err
		}

		p, err := b.Client.PrepareReplace(ctx, snapshots[db.Name], db.Name, strategy)
		if err != nil {
			abortAll()
			return fmt.Errorf("failed to prepare database '%s': %w", db.Name, err)
		}
		prepared = append(prepared, p)
	}

	if err := ctx.Err(); err != nil {
		abortAll()
		return err
	}

	for i, db := range b.Config.Databases {
		if err := prepared[i].Commit(ctx); err != nil {
			for _, p := range prepared[i+1:] {
				p.Abort(ctx)
			}
			b.Metadata.CurrentBranch = ""
			_ = b.Metadata.Save()
			return fmt.Errorf(
				"failed to restore database '%s': %w (working databases are now inconsistent across branches: "+
					"run 'pgbranch checkout %s' or 'pgbranch reset' to recover)",
				db.Name, err, branchName,
			)
		}
	}

	return nil
}

// DeleteBranch removes a branch and its associated snapshot databases.
// Returns an error if trying to delete the current branch or a protected
// branch without force. If dropping some snapshot databases fails, the others
// are still attempted, the errors are joined and returned, and the branch is
// kept with the snapshots that remain, so the delete can be retried.
func (b *Brancher) DeleteBranch(ctx context.Context, name string, force bool) error {
	if name == b.Metadata.CurrentBranch && !force {
		return currentBranchError(name)
	}

	branch, ok := b.Metadata.GetBranch(name)
	if !ok {
		return branchNotFound(name)
	}
	if branch.Protected && !force {
		return protectedBranchError(name)
	}

	var errs []error
	for db, snap := range branch.Snapshots {
		if snap != "" {
			if err := b.Client.DropDatabaseByName(ctx, snap); err != nil {
				errs = append(errs, fmt.Errorf("database '%s': %w", db, err))
				continue
			}
		}
		delete(branch.Snapshots, db)
		delete(branch.Sizes, db)
	}

	if len(errs) == 0 {
		if err := b.Metadata.DeleteBranch(name); err != nil {
			errs = append(errs, err)
		}
		if b.Metadata.CurrentBranch == name {
			b.Metadata.CurrentBranch = ""
		}
	} else {
		branch.Snapshot = branch.Snapshots[b.Config.PrimaryDatabase()]
	}

	if err := b.Metadata.Save(); err != nil {
		errs = append(errs, fmt.Errorf("failed to save metadata: %w", err))
	}

	if len(errs) > 0 {
		return fmt.Errorf("failed to delete branch '%s': %w", name, errors.Join(errs...))
	}

	return nil
}

// BranchInfo contains information about a branch for display purposes.
type BranchInfo struct {
	Name      string
	IsCurrent bool
	Branch    *storage.Branch
}

// ListBranches returns all branches sorted alphabetically by name.
func (b *Brancher) ListBranches() []BranchInfo {
	branches := make([]BranchInfo, 0, len(b.Metadata.Branches))

	for name, branch := range b.Metadata.Branches {
		branches = append(branches, BranchInfo{
			Name:      name,
			IsCurrent: name == b.Metadata.CurrentBranch,
			Branch:    branch,
		})
	}

	sort.Slice(branches, func(i, j int) bool {
		return branches[i].Name < branches[j].Name
	})

	return branches
}

// CurrentBranch returns the name of the currently checked out branch.
func (b *Brancher) CurrentBranch() string {
	return b.Metadata.CurrentBranch
}

// Status returns the current branch name and total number of branches.
func (b *Brancher) Status() (currentBranch string, branchCount int) {
	return b.Metadata.CurrentBranch, len(b.Metadata.Branches)
}

// UpdateBranch updates an existing branch's snapshots to match the current
// state of the working databases.
func (b *Brancher) UpdateBranch(ctx context.Context, name string) error {
	branch, ok := b.Metadata.GetBranch(name)
	if !ok {
		return branchNotFound(name)
	}
	if branch.Snapshots == nil {
		branch.Snapshots = make(map[string]string, len(b.Config.Databases))
	}

	for _, db := range b.Config.Databases {
		snap, ok := branch.Snapshots[db.Name]
		if !ok || snap == "" {
			snap = b.Metadata.SnapshotName(db.Name, name)
			branch.Snapshots[db.Name] = snap
		}

		strategy, err := parseStrategy(db.Strategy)
		if err != nil {
			return err
		}

		if err := b.Client.ReplaceDatabase(ctx, db.Name, snap, strategy); err != nil {
			return fmt.Errorf("failed to update database '%s' for branch '%s': %w", db.Name, name, err)
		}
		b.RecordSize(ctx, branch, db.Name)
	}

	branch.Snapshot = branch.Snapshots[b.Config.PrimaryDatabase()]

	return b.Metadata.Save()
}

// Reset recreates the working databases from the given branch's snapshots
// (from the baseline branch if from is empty), discarding all current
// state, then overwrites the current branch's snapshots with the result.
func (b *Brancher) Reset(ctx context.Context, from string) error {
	if from == "" {
		from = b.Config.BaselineBranchOrDefault()
	}

	branch, ok := b.Metadata.GetBranch(from)
	if !ok {
		return branchNotFound(from)
	}

	if err := b.replaceAllDatabases(ctx, from, branch.Snapshots); err != nil {
		return err
	}

	if current := b.Metadata.CurrentBranch; current != "" {
		if err := b.UpdateBranch(ctx, current); err != nil {
			return err
		}
	}

	return nil
}

// Sync checks out the DB branch matching gitBranch, creating it first if it
// doesn't exist yet. A newly created branch is cloned per NewBranchFrom:
// from the baseline branch if it exists as a DB branch (config
// new_branch_from "baseline", the default), otherwise from the current
// working state.
func (b *Brancher) Sync(ctx context.Context, gitBranch string) error {
	if b.Metadata.BranchExists(gitBranch) {
		return b.Checkout(ctx, gitBranch)
	}

	from := ""
	if b.Config.NewBranchFromOrDefault() == "baseline" {
		baseline := b.Config.BaselineBranchOrDefault()
		if b.Metadata.BranchExists(baseline) {
			from = baseline
		}
	}

	if err := b.CreateBranch(ctx, gitBranch, from); err != nil {
		return err
	}

	return b.Checkout(ctx, gitBranch)
}

// GoneBranches returns the DB branches whose git branch no longer exists
// locally, excluding the baseline branch, the current branch and protected
// branches.
func (b *Brancher) GoneBranches(localGitBranches []string) []string {
	existing := make(map[string]bool, len(localGitBranches))
	for _, n := range localGitBranches {
		existing[n] = true
	}

	baseline := b.Config.BaselineBranchOrDefault()

	var gone []string
	for _, info := range b.ListBranches() {
		if info.Name == baseline || info.IsCurrent || info.Branch.Protected {
			continue
		}
		if !existing[info.Name] {
			gone = append(gone, info.Name)
		}
	}

	sort.Strings(gone)
	return gone
}

// DefaultStaleDays is the default number of days after which a branch
// is considered stale.
const DefaultStaleDays = 7

// GetStaleBranches returns branches that haven't been accessed in the
// specified number of days, sorted by staleness (oldest first). The current
// branch, the baseline branch and protected branches are never reported as
// stale, so `prune` can never suggest deleting any of them.
func (b *Brancher) GetStaleBranches(staleDays int) []BranchInfo {
	baseline := b.Config.BaselineBranchOrDefault()

	staleBranches := b.Metadata.GetStaleBranches(staleDays)
	result := make([]BranchInfo, 0, len(staleBranches))

	for _, branch := range staleBranches {
		if branch.Name == b.Metadata.CurrentBranch || branch.Name == baseline {
			continue
		}
		result = append(result, BranchInfo{
			Name:      branch.Name,
			IsCurrent: branch.Name == b.Metadata.CurrentBranch,
			Branch:    branch,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Branch.DaysSinceLastAccess() > result[j].Branch.DaysSinceLastAccess()
	})

	return result
}

// PruneBranches deletes multiple branches by name, returning the list of
// successfully deleted branches and any errors encountered. The current
// branch and protected branches are not deleted but reported as errors.
func (b *Brancher) PruneBranches(ctx context.Context, names []string) (deleted []string, errs []error) {
	for _, name := range names {
		if err := b.DeleteBranch(ctx, name, false); err != nil {
			errs = append(errs, fmt.Errorf("failed to delete '%s': %w", name, err))
		} else {
			deleted = append(deleted, name)
		}
	}
	return deleted, errs
}

// SetProtected marks a branch as protected, or removes the protection.
func (b *Brancher) SetProtected(name string, protected bool) error {
	branch, ok := b.Metadata.GetBranch(name)
	if !ok {
		return branchNotFound(name)
	}
	branch.Protected = protected
	return b.Metadata.Save()
}

// RecordSize measures branch's snapshot of db and stores the size on branch.
// If it cannot be measured the size is left unknown. The caller saves the
// metadata.
func (b *Brancher) RecordSize(ctx context.Context, branch *storage.Branch, db string) {
	delete(branch.Sizes, db)
	size, err := b.Client.Size(ctx, branch.Snapshots[db])
	if err != nil {
		return
	}
	if branch.Sizes == nil {
		branch.Sizes = make(map[string]int64, len(branch.Snapshots))
	}
	branch.Sizes[db] = size
}

const sizeWorkers = 8

// MeasureSizes measures every snapshot whose size is not recorded yet and
// returns the sizes by snapshot database name. It does not change metadata;
// pass the result to SetSizes. If some snapshots cannot be measured, the
// others are still returned along with the joined errors.
func (b *Brancher) MeasureSizes(ctx context.Context) (map[string]int64, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		errs  []error
		sizes = make(map[string]int64)
		slots = make(chan struct{}, sizeWorkers)
	)

	for _, branch := range b.Metadata.Branches {
		for db, snap := range branch.Snapshots {
			if _, ok := branch.Sizes[db]; ok {
				continue
			}
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()

				size, err := b.Client.Size(ctx, snap)

				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", snap, err))
					return
				}
				sizes[snap] = size
			})
		}
	}

	wg.Wait()
	return sizes, errors.Join(errs...)
}

// SetSizes records sizes, keyed by snapshot database name, for the snapshots
// that have none recorded yet.
func (b *Brancher) SetSizes(sizes map[string]int64) error {
	for _, branch := range b.Metadata.Branches {
		for db, snap := range branch.Snapshots {
			size, measured := sizes[snap]
			if _, known := branch.Sizes[db]; known || !measured {
				continue
			}
			if branch.Sizes == nil {
				branch.Sizes = make(map[string]int64, len(branch.Snapshots))
			}
			branch.Sizes[db] = size
		}
	}
	return b.Metadata.Save()
}

// OrphanDatabases returns the databases on the server that look like
// snapshots or temporary clones of this workspace's databases but belong to
// no branch, e.g. because an operation was killed. Another workspace managing
// a database of the same name on the same server looks identical, so confirm
// with the user before dropping any of them.
func (b *Brancher) OrphanDatabases(ctx context.Context) ([]string, error) {
	names, err := b.Client.DatabaseNames(ctx)
	if err != nil {
		return nil, err
	}

	known := make(map[string]bool)
	for _, db := range b.Config.Databases {
		known[db.Name] = true
	}
	for _, branch := range b.Metadata.Branches {
		for _, snap := range branch.Snapshots {
			known[snap] = true
		}
	}

	isSnapshot := func(name string) bool {
		return slices.ContainsFunc(b.Config.Databases, func(db config.DatabaseConfig) bool {
			return strings.HasPrefix(name, storage.SnapshotDBName(db.Name, ""))
		})
	}

	scratch := make(map[string]bool)
	for name := range known {
		scratch[postgres.ScratchDBName(name)] = true
	}
	for _, name := range names {
		if isSnapshot(name) {
			scratch[postgres.ScratchDBName(name)] = true
		}
	}

	var orphans []string
	for _, name := range names {
		if !known[name] && (isSnapshot(name) || scratch[name]) {
			orphans = append(orphans, name)
		}
	}
	return orphans, nil
}
