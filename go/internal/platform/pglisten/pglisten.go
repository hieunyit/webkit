// Package pglisten holds what the dedicated LISTEN connections (jobs wake-up, plugin state) share.
package pglisten

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Wait waits up to idle for a notification on a LISTEN connection. When none comes it checks the
// connection with a query that must answer within timeout, and returns (nil, nil): a connection a NAT or a load
// balancer dropped without a reset looks exactly like a quiet one (pgx's TCP keepalive needs ~50 minutes to notice).
// Any error means the connection must be replaced.
func Wait(ctx context.Context, conn *pgx.Conn, idle, timeout time.Duration) (*pgconn.Notification, error) {
	wctx, cancel := context.WithTimeout(ctx, idle)
	n, err := conn.WaitForNotification(wctx)
	cancel()
	if err == nil {
		return n, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if wctx.Err() == nil || conn.IsClosed() { // not our own idle timeout
		return nil, err
	}
	pctx, pcancel := context.WithTimeout(ctx, timeout)
	defer pcancel()
	if err := conn.Ping(pctx); err != nil { // notifications that arrive meanwhile stay queued for the next call
		return nil, fmt.Errorf("listen keepalive: %w", err)
	}
	return nil, nil
}
