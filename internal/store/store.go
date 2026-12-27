// Package store gives access to PostgreSQL.
package store

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is a pool of connections for one database role.
type Store struct{ pool *pgxpool.Pool }

// Who identifies the caller to row-level security. The zero value sees no private row.
type Who struct{ User, Space uuid.UUID }

// Open is OpenSized with a pool of 8 connections.
func Open(ctx context.Context, url string) (*Store, error) { return OpenSized(ctx, url, 8) }

// OpenSized prepares a pool of at most size connections, unless the URL sets pool_max_conns. Its
// statements and idle transactions have a time limit, unless the URL sets its own.
// It does not connect: the database may be down.
func OpenSized(ctx context.Context, url string, size int32) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	// pgxpool removes its own settings from the config it returns, so parse again to see them.
	raw, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	if _, set := raw.RuntimeParams["pool_max_conns"]; !set {
		cfg.MaxConns = size
	}
	// The few connections of a pool serve every family: no one request may keep one. Migrations and
	// backups connect on their own, without these limits.
	for name, limit := range map[string]string{"statement_timeout": "5s", "idle_in_transaction_session_timeout": "10s"} {
		if _, set := raw.RuntimeParams[name]; !set {
			cfg.ConnConfig.RuntimeParams[name] = limit
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &Store{pool}, nil
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Close releases the connections.
func (s *Store) Close() { s.pool.Close() }

// Read runs fn in a read-only transaction on behalf of who, on one snapshot: what several statements
// read agrees. The checks of the database that refuse a snapshot concern writes only.
func (s *Store) Read(ctx context.Context, who Who, fn func(pgx.Tx) error) error {
	return s.tx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, who, fn)
}

// Write runs fn in a transaction on behalf of who, committed if fn returns nil.
func (s *Store) Write(ctx context.Context, who Who, fn func(pgx.Tx) error) error {
	return s.tx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, who, fn)
}

func (s *Store) tx(ctx context.Context, opts pgx.TxOptions, who Who, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		// true: the identity ends with the transaction and never follows the connection.
		_, err := tx.Exec(ctx, "SELECT set_config('app.user_id', $1, true), set_config('app.space_id', $2, true)",
			setting(who.User), setting(who.Space))
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func setting(id uuid.UUID) string {
	if id == uuid.Nil() {
		return ""
	}
	return id.String()
}
