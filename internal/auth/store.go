package auth

// Sessions are those of alexedwards/scs, which makes the token, hashes it, sets how long it lasts and
// writes its cookie. This is its store, on our table: who, which key and which device are columns, so
// that listing and ending sessions stay plain SQL.

import (
	"context"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/alexedwards/scs/v2"
	"github.com/jackc/pgx/v5"
)

// stored is what scs carries of one session. A new one has no ID yet.
type stored struct {
	Session    Session
	Used       time.Time
	Device     string
	Credential []byte
}

func init() { gob.Register(stored{}) }

const (
	sessionValue = "session"
	// noEnd is the absolute lifetime that scs asks for: a session ends SessionTTL after its last use.
	noEnd = 100 * 365 * 24 * time.Hour
)

func (s *Service) newSessions() *scs.SessionManager {
	m := scs.New()
	m.Store = sessionStore{s}
	m.HashTokenInStore = true
	m.IdleTimeout, m.Lifetime = SessionTTL, noEnd
	// The __Host- prefix and Secure want TLS, which http://localhost does without.
	m.Cookie.Name, m.Cookie.Secure = "__Host-talent", !s.Local()
	if s.Local() {
		m.Cookie.Name = "talent"
	}
	return m
}

// SetCookie gives the browser the token of its session, or takes the cookie back when token is empty.
func (s *Service) SetCookie(w http.ResponseWriter, token string) {
	var expiry time.Time
	if token != "" {
		expiry = time.Now().Add(SessionTTL)
	}
	s.sessions.WriteSessionCookie(context.Background(), w, token, expiry)
}

// scs calls its store with a context and no transaction: ours travels in the context, so that a session
// is opened or renewed in the same transaction as what allows it.
type txKey struct{}

func withTx(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, txKey{}, tx)
}

func txOf(ctx context.Context) (pgx.Tx, error) {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return tx, nil
	}
	return nil, errors.New("session: no transaction")
}

type sessionStore struct{ s *Service }

// raw is the hash as the table holds it; scs gives it in base64.
func raw(hash string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(hash) }

func (st sessionStore) FindCtx(ctx context.Context, hash string) ([]byte, bool, error) {
	tx, err := txOf(ctx)
	if err != nil {
		return nil, false, err
	}
	key, err := raw(hash)
	if err != nil {
		return nil, false, err
	}
	var row stored
	v := &row.Session
	err = tx.QueryRow(ctx, `SELECT id, user_id, verified_at, limited, used_at FROM session
		WHERE token_hash = $1 AND expires_at > $2`, key, st.s.now()).Scan(&v.ID, &v.User, &v.VerifiedAt, &v.Limited, &row.Used)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b, err := st.s.sessions.Codec.Encode(time.Now().Add(noEnd), map[string]any{sessionValue: row})
	return b, err == nil, err
}

// CommitCtx inserts a new session and only updates one that was found: a session revoked meanwhile is
// never written again.
func (st sessionStore) CommitCtx(ctx context.Context, hash string, b []byte, expiry time.Time) error {
	tx, err := txOf(ctx)
	if err != nil {
		return err
	}
	_, values, err := st.s.sessions.Codec.Decode(b)
	if err != nil {
		return err
	}
	row, ok := values[sessionValue].(stored)
	if !ok {
		return errors.New("session: nothing to store")
	}
	// scs counts from the real clock; what it says of the duration is kept on the clock of the service.
	now := st.s.now()
	expires := now.Add(time.Until(expiry).Round(time.Second))
	if row.Session.ID != uuid.Nil() {
		_, err = tx.Exec(ctx, "UPDATE session SET used_at = $2, expires_at = $3 WHERE id = $1", row.Session.ID, now, expires)
		return err
	}
	key, err := raw(hash)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO session (id, token_hash, user_id, device, limited, created_at, used_at, verified_at, expires_at, credential_id)
		VALUES ($1, $2, $3, $4, $5, $6, $6, $6, $7, $8)`,
		uuid.NewV7(), key, row.Session.User, row.Device, row.Session.Limited, now, expires, row.Credential)
	return err
}

func (st sessionStore) DeleteCtx(ctx context.Context, hash string) error {
	tx, err := txOf(ctx)
	if err != nil {
		return err
	}
	key, err := raw(hash)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM session WHERE token_hash = $1", key)
	return err
}

// The methods without a context are what scs asks of a store; it calls those with one.
func (st sessionStore) Find(hash string) ([]byte, bool, error) {
	return st.FindCtx(context.Background(), hash)
}

func (st sessionStore) Commit(hash string, b []byte, expiry time.Time) error {
	return st.CommitCtx(context.Background(), hash, b, expiry)
}

func (st sessionStore) Delete(hash string) error { return st.DeleteCtx(context.Background(), hash) }
