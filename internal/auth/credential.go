package auth

import (
	"context"
	"encoding/base64"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Key is one line of the list of a person's passkeys.
type Key struct {
	ID       string    `json:"id"`
	Device   string    `json:"device"`
	Created  time.Time `json:"created_at"`
	LastUsed time.Time `json:"last_used_at"`
	// Current: this key opened the session that asks.
	Current bool `json:"current"`
}

// Keys lists the passkeys of the person of sess, the oldest first.
func (s *Service) Keys(ctx context.Context, sess Session) (list []Key, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, device, created_at, last_used_at,
			coalesce(id = (SELECT credential_id FROM session WHERE id = $2), false)
			FROM credential WHERE user_id = $1 ORDER BY created_at, id`, sess.User, sess.ID)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (k Key, err error) {
			var id []byte
			err = row.Scan(&id, &k.Device, &k.Created, &k.LastUsed, &k.Current)
			k.ID = base64.RawURLEncoding.EncodeToString(id)
			return k, err
		})
		return err
	})
	return list, err
}

// DeleteKey removes one of the person's own keys, and ends the sessions that it opened,
// except the one that asks. The caller has checked a recent verification.
func (s *Service) DeleteKey(ctx context.Context, sess Session, id string) error {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return ErrNotFound
	}
	return s.write(ctx, func(tx pgx.Tx) error {
		// Also serialises two deletions, which could otherwise remove the last two keys.
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		return deleteKey(ctx, tx, sess.User, sess.ID, raw)
	})
}

func deleteKey(ctx context.Context, tx pgx.Tx, user, keep uuid.UUID, id []byte) error {
	// The key goes first: see revokeAll.
	tag, err := tx.Exec(ctx, "DELETE FROM credential WHERE id = $1 AND user_id = $2", id, user)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	var left bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM credential WHERE user_id = $1)", user).Scan(&left); err != nil {
		return err
	}
	if !left {
		return ErrLastCredential // rolls the deletion back
	}
	_, err = tx.Exec(ctx, "DELETE FROM session WHERE user_id = $1 AND credential_id = $2 AND id <> $3", user, id, keep)
	return err
}
