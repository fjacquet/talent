package auth

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
)

const codeCount = 10

// Crockford's alphabet: no I, L, O or U to confuse or to spell with.
var codeEncoding = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// newCode is 80 random bits, as four groups of four symbols.
func newCode() string {
	b := make([]byte, 10)
	rand.Read(b)
	c := codeEncoding.EncodeToString(b)
	return c[:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:]
}

// codeHash ignores case and separators, which people type as they like.
func codeHash(code string) []byte {
	return hashOf(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code)))
}

// replaceCodes gives user ten new codes and voids the others.
func replaceCodes(ctx context.Context, tx pgx.Tx, user uuid.UUID) ([]string, error) {
	if _, err := tx.Exec(ctx, "DELETE FROM recovery_code WHERE user_id = $1", user); err != nil {
		return nil, err
	}
	codes := make([]string, codeCount)
	for i := range codes {
		codes[i] = newCode()
		if _, err := tx.Exec(ctx, "INSERT INTO recovery_code (hash, user_id) VALUES ($1, $2)", codeHash(codes[i]), user); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// RegenerateCodes replaces the codes of the person of sess. The caller has checked a recent verification.
func (s *Service) RegenerateCodes(ctx context.Context, sess Session) (codes []string, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		codes, err = replaceCodes(ctx, tx, sess.User)
		return err
	})
	return codes, err
}

// Recover uses up one code and opens a session that can only add a key.
func (s *Service) Recover(ctx context.Context, code, userAgent string) (session string, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		var user uuid.UUID
		err := tx.QueryRow(ctx, "DELETE FROM recovery_code WHERE hash = $1 RETURNING user_id", codeHash(code)).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLogin
		}
		if err != nil {
			return err
		}
		session, err = s.createSession(ctx, tx, user, userAgent, true, nil)
		return err
	})
	return session, err
}

// revokeAll removes every way in of user. The keys go first: a login under way holds a lock
// on its key, so the session that it opens is committed before the sessions are deleted.
func revokeAll(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	if err := lockUser(ctx, tx, user); err != nil {
		return err
	}
	for _, q := range []string{
		"DELETE FROM credential WHERE user_id = $1",
		"DELETE FROM recovery_code WHERE user_id = $1",
		"DELETE FROM session WHERE user_id = $1",
		"DELETE FROM access_token WHERE user_id = $1",
		// Links that a thief of the account may have prepared.
		"DELETE FROM invitation WHERE created_by = $1",
	} {
		if _, err := tx.Exec(ctx, q, user); err != nil {
			return err
		}
	}
	return nil
}

// voidRecoveryLinks drops the unused recovery links of user. Only a finished recovery does: after a
// mere new key, which a thief can add, the person would lose their last way back.
func voidRecoveryLinks(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	_, err := tx.Exec(ctx, "DELETE FROM invitation WHERE user_id = $1 AND used_at IS NULL", user)
	return err
}

// InviteRecovery returns a link that gives new keys to user. Only the operator calls it:
// whoever holds it becomes that person. Unlike the other invitations it does not need
// TALENT_OPERATOR: that person read the announcement when they registered.
func (s *Service) InviteRecovery(ctx context.Context, user uuid.UUID) (link string, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		var known bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM app_user WHERE id = $1)", user).Scan(&known); err != nil {
			return err
		}
		if !known {
			return ErrNoUser
		}
		// One link at a time: an older one found later must not work.
		if _, err := tx.Exec(ctx, "DELETE FROM invitation WHERE user_id = $1", user); err != nil {
			return err
		}
		link, _, err = s.invite(ctx, tx, "recovery", nil, nil, &user)
		return err
	})
	return link, err
}
