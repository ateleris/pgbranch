package postgres

import (
	"context"
	"fmt"
	"time"
)

// CloneDatabase copies src into dst using the given strategy (StrategyAuto is
// resolved against src). dst must not already exist. If cloning fails, dst is
// dropped so no partial database is left behind.
func (c *Client) CloneDatabase(ctx context.Context, src, dst string, s Strategy) (err error) {
	defer func(start time.Time) {
		c.logOp("clone database", start, err, "from", src, "to", dst, "strategy", s)
	}(time.Now())

	if err := checkIdentifierLen(src); err != nil {
		return fmt.Errorf("failed to clone database: %w", err)
	}
	if err := checkIdentifierLen(dst); err != nil {
		return fmt.Errorf("failed to clone database: %w", err)
	}

	exists, err := c.Exists(ctx, dst)
	if err != nil {
		return fmt.Errorf("failed to clone database: %w", err)
	}
	if exists {
		return fmt.Errorf("failed to clone database: %w: %q", ErrDatabaseExists, dst)
	}

	resolved, err := c.ResolveStrategy(ctx, src, s)
	if err != nil {
		return fmt.Errorf("failed to clone database: %w", err)
	}

	switch resolved {
	case StrategyTemplate:
		err = c.cloneTemplate(ctx, src, dst)
	case StrategyDump:
		err = c.cloneDump(ctx, src, dst)
	default:
		err = fmt.Errorf("unknown clone strategy %q", resolved)
	}

	if err != nil {
		c.DiscardDatabase(ctx, dst)
		return fmt.Errorf("failed to clone database %s into %s: %w", src, dst, err)
	}
	return nil
}

// cloneTemplate clones src into dst with CREATE DATABASE ... TEMPLATE ...,
// retrying if src is briefly busy.
func (c *Client) cloneTemplate(ctx context.Context, src, dst string) error {
	return c.CreateDatabaseFromTemplate(ctx, src, dst)
}
