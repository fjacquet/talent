package auth

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

const (
	// SessionTTL is how long a session lasts after its last recorded use.
	SessionTTL = 30 * 24 * time.Hour
	// renewAfter limits the writes: a use is recorded at most once per hour.
	renewAfter = time.Hour
	recentFor  = 10 * time.Minute
)

// Session is a signed-in browser.
type Session struct {
	ID, User   uuid.UUID
	VerifiedAt time.Time
	// Limited: opened with a recovery code and no new key added yet.
	Limited bool
	// Renewed: this use extended the session, so the cookie must be sent again.
	Renewed bool
}

// Recent reports whether a key was verified in the last ten minutes. The people of the demonstration
// have no key to verify.
func (s *Service) Recent(sess Session) bool {
	return s.now().Sub(sess.VerifiedAt) <= recentFor || s.isDemo(sess.User)
}

// lockUser makes the changes to one person's ways in happen one at a time, until the transaction ends.
func lockUser(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", user.String())
	return err
}

// holdSession is for writes that would outlive the session, such as a key, codes or an invitation.
// It refuses a session revoked since it was checked, and makes a revocation wait for the write.
func holdSession(ctx context.Context, tx pgx.Tx, sess Session) error {
	if err := lockUser(ctx, tx, sess.User); err != nil {
		return err
	}
	// The row lock makes a logout or a revocation, which take no other lock, wait as well.
	var id uuid.UUID
	err := tx.QueryRow(ctx, "SELECT id FROM session WHERE id = $1 AND user_id = $2 FOR UPDATE", sess.ID, sess.User).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoSession
	}
	return err
}

// Authenticate returns the session of a token, and extends it.
func (s *Service) Authenticate(ctx context.Context, token string) (sess Session, err error) {
	now := s.now()
	err = s.write(ctx, func(tx pgx.Tx) error {
		var used time.Time
		err := tx.QueryRow(ctx, `SELECT id, user_id, verified_at, limited, used_at FROM session
			WHERE token_hash = $1 AND expires_at > $2`, hashOf(token), now).
			Scan(&sess.ID, &sess.User, &sess.VerifiedAt, &sess.Limited, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil || now.Sub(used) < renewAfter {
			return err
		}
		sess.Renewed = true
		_, err = tx.Exec(ctx, "UPDATE session SET used_at = $2, expires_at = $3 WHERE id = $1", sess.ID, now, now.Add(SessionTTL))
		return err
	})
	return sess, err
}

func (s *Service) createSession(ctx context.Context, tx pgx.Tx, user uuid.UUID, userAgent string, limited bool, credential []byte) (string, error) {
	now := s.now()
	if _, err := tx.Exec(ctx, "DELETE FROM session WHERE expires_at <= $1", now); err != nil {
		return "", err
	}
	token, hash := newToken()
	_, err := tx.Exec(ctx, `INSERT INTO session (id, token_hash, user_id, device, limited, created_at, used_at, verified_at, expires_at, credential_id)
		VALUES ($1, $2, $3, $4, $5, $6, $6, $6, $7, $8)`,
		uuid.NewV7(), hash, user, device(userAgent), limited, now, now.Add(SessionTTL), credential)
	return token, err
}

// device names the browser and system of a user agent, the only thing kept of it.
func device(userAgent string) string {
	first := func(pairs [][2]string) string {
		for _, p := range pairs {
			if strings.Contains(userAgent, p[0]) {
				return p[1]
			}
		}
		return ""
	}
	// Order matters: Edge says Chrome and Safari, Chrome says Safari, an iPad may say Mac.
	browser := first([][2]string{{"Edg", "Edge"}, {"Firefox", "Firefox"}, {"FxiOS", "Firefox"},
		{"Chrome", "Chrome"}, {"CriOS", "Chrome"}, {"Safari", "Safari"}})
	system := first([][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"},
		{"Windows", "Windows"}, {"Mac OS", "Mac"}, {"Macintosh", "Mac"}, {"Linux", "Linux"}})
	return strings.Trim(browser+" · "+system, " ·")
}

// Device is one line of the list of a person's sessions.
type Device struct {
	ID       uuid.UUID `json:"id"`
	Label    string    `json:"device"`
	Created  time.Time `json:"created_at"`
	LastUsed time.Time `json:"last_used_at"`
	Current  bool      `json:"current"`
}

// Sessions lists the live sessions of the person of sess.
func (s *Service) Sessions(ctx context.Context, sess Session) (list []Device, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, device, created_at, used_at, id = $3 FROM session
			WHERE user_id = $1 AND expires_at > $2 ORDER BY used_at DESC, id`, sess.User, s.now(), sess.ID)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Device])
		return err
	})
	return list, err
}

// Revoke ends one of the person's own sessions. It reports false for any other id.
func (s *Service) Revoke(ctx context.Context, user, id uuid.UUID) (found bool, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM session WHERE id = $1 AND user_id = $2", id, user)
		found = tag.RowsAffected() == 1
		return err
	})
	return found, err
}
