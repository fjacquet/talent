package store

import "github.com/jackc/pgx/v5/pgxpool"

// Pool lets tests look at a connection outside Read and Write.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }
