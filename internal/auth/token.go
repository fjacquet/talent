package auth

// Personal tokens: they let a program read, as one person in one family, and nothing else. They open
// /mcp alone, never the API.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	// TokenPrefix makes a token recognisable, by people and by secret scanners.
	TokenPrefix = "talent_mcp_"
	tokenTTL    = 90 * 24 * time.Hour
	maxTokens   = 10
)

var ErrTooManyTokens = &Error{409, "too_many_tokens", ""}

// Token is one line of the list of a person's tokens. The token itself is never read again.
type Token struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Space     uuid.UUID  `json:"space_id"`
	SpaceName string     `json:"space_name"`
	Created   time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used_at,omitempty"`
	Expires   time.Time  `json:"expires_at"`
}

// CreateToken gives the person of sess a token for one of their families. The caller has checked a
// recent verification.
func (s *Service) CreateToken(ctx context.Context, sess Session, space uuid.UUID, name string) (token string, out Token, err error) {
	if name, err = cleanName(name, "name"); err != nil {
		return "", out, err
	}
	now := s.now()
	err = s.write(ctx, func(tx pgx.Tx) error {
		// Also makes two creations wait, which could otherwise both pass the limit.
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM access_token WHERE expires_at <= $1", now); err != nil {
			return err
		}
		out = Token{ID: uuid.NewV7(), Name: name, Space: space, Created: now, Expires: now.Add(tokenTTL)}
		var held int
		err := tx.QueryRow(ctx, `SELECT s.name, (SELECT count(*) FROM access_token WHERE user_id = $1)
			FROM membership m JOIN space s ON s.id = m.space_id
			WHERE m.user_id = $1 AND m.space_id = $2 AND s.deleted_at IS NULL`, sess.User, space).Scan(&out.SpaceName, &held)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if held >= maxTokens {
			return ErrTooManyTokens
		}
		random, _ := newToken()
		token = TokenPrefix + random
		_, err = tx.Exec(ctx, `INSERT INTO access_token (id, token_hash, user_id, space_id, name, created_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, out.ID, hashOf(token), sess.User, space, name, out.Created, out.Expires)
		return err
	})
	if err != nil {
		return "", Token{}, err
	}
	return token, out, nil
}

// Tokens lists the live tokens of user, the newest first.
func (s *Service) Tokens(ctx context.Context, user uuid.UUID) (list []Token, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.name, t.space_id, s.name, t.created_at, t.used_at, t.expires_at
			FROM access_token t JOIN space s ON s.id = t.space_id
			WHERE t.user_id = $1 AND t.expires_at > $2 AND s.deleted_at IS NULL ORDER BY t.created_at DESC, t.id`, user, s.now())
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Token])
		return err
	})
	return list, err
}

// RevokeToken ends one of the person's own tokens. It reports false for any other id.
func (s *Service) RevokeToken(ctx context.Context, user, id uuid.UUID) (found bool, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM access_token WHERE id = $1 AND user_id = $2", id, user)
		found = tag.RowsAffected() == 1
		return err
	})
	return found, err
}

// TokenBearer says whom a token reads as, and records its use. Unknown, expired, revoked, and the token
// of a deleted family all answer ErrNoSession.
func (s *Service) TokenBearer(ctx context.Context, token string) (who store.Who, err error) {
	now := s.now()
	err = s.write(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var used *time.Time
		err := tx.QueryRow(ctx, `SELECT t.id, t.user_id, t.space_id, t.used_at FROM access_token t
			JOIN space s ON s.id = t.space_id
			WHERE t.token_hash = $1 AND t.expires_at > $2 AND s.deleted_at IS NULL`, hashOf(token), now).
			Scan(&id, &who.User, &who.Space, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil || used != nil && now.Sub(*used) < renewAfter {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE access_token SET used_at = $2 WHERE id = $1", id, now)
		return err
	})
	if err != nil {
		return store.Who{}, err
	}
	return who, nil
}
