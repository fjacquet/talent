package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CeremonyTTL bounds the time between the two halves of a ceremony.
const CeremonyTTL = 5 * time.Minute

// The kinds of ceremony. A finish only accepts what its own begin stored.
const (
	kindAccept     = "accept"
	kindLogin      = "login"
	kindReauth     = "reauth"
	kindCredential = "credential"
)

// ceremony is what the server remembers between begin and finish.
type ceremony struct {
	Session                   webauthn.SessionData
	User, SessionID           uuid.UUID
	Name, SpaceName, Timezone string
	Invitation                []byte
}

type user struct {
	id    uuid.UUID
	name  string
	creds []webauthn.Credential
}

func (u *user) WebAuthnID() []byte                         { return u.id[:] }
func (u *user) WebAuthnName() string                       { return u.name }
func (u *user) WebAuthnDisplayName() string                { return u.name }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func loadUser(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*user, error) {
	u := &user{id: id}
	if err := tx.QueryRow(ctx, "SELECT name FROM app_user WHERE id = $1", id).Scan(&u.name); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT data FROM credential WHERE user_id = $1 ORDER BY created_at", id)
	if err != nil {
		return nil, err
	}
	u.creds, err = pgx.CollectRows(rows, pgx.RowTo[webauthn.Credential])
	return u, err
}

// putCeremony stores c and returns the token that binds it to one browser.
func (s *Service) putCeremony(ctx context.Context, kind string, c ceremony) (string, error) {
	token, hash := newToken()
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	now := s.now()
	return token, s.write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM ceremony WHERE expires_at <= $1", now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO ceremony (token_hash, kind, data, expires_at) VALUES ($1, $2, $3, $4)",
			hash, kind, data, now.Add(CeremonyTTL))
		return err
	})
}

// takeCeremony removes the ceremony, in its own transaction: a failed answer uses it up too.
func (s *Service) takeCeremony(ctx context.Context, kind, token string, refusal error) (c ceremony, err error) {
	err = s.write(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "DELETE FROM ceremony WHERE token_hash = $1 AND kind = $2 AND expires_at > $3 RETURNING data",
			hashOf(token), kind, s.now()).Scan(&c)
		if errors.Is(err, pgx.ErrNoRows) {
			return refusal
		}
		return err
	})
	return c, err
}

func (s *Service) beginRegistration(ctx context.Context, kind string, u *user, c ceremony) (*protocol.CredentialCreation, string, error) {
	options, session, err := s.wa.BeginRegistration(u,
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()))
	if err != nil {
		return nil, "", err
	}
	c.Session, c.User, c.Name = *session, u.id, u.name
	token, err := s.putCeremony(ctx, kind, c)
	return options, token, err
}

// verifyRegistration checks the answer of the authenticator against the ceremony.
func (s *Service) verifyRegistration(c ceremony, response []byte) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return nil, ErrCeremony
	}
	cred, err := s.wa.CreateCredential(&user{id: c.User, name: c.Name}, c.Session, parsed)
	if err != nil {
		return nil, ErrCeremony
	}
	return cred, nil
}

func (s *Service) addCredential(ctx context.Context, tx pgx.Tx, user uuid.UUID, cred *webauthn.Credential, userAgent string) error {
	_, err := tx.Exec(ctx, `INSERT INTO credential (id, user_id, data, device, created_at, last_used_at)
		VALUES ($1, $2, $3, $4, $5, $5)`, cred.ID, user, cred, device(userAgent), s.now())
	// An authenticator that names a key like an existing one is refused, not believed.
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrCeremony
	}
	return err
}

// updateCredential records the counter and flags of a use. It fails if the key was revoked meanwhile.
func (s *Service) updateCredential(ctx context.Context, tx pgx.Tx, user uuid.UUID, cred *webauthn.Credential) error {
	// A counter that goes back is a sign, not a proof, of a copied key: passkeys synced between
	// devices do not count at all.
	if cred.Authenticator.CloneWarning {
		s.Log.Warn("passkey clone warning: signature counter did not increase", "user", user)
	}
	tag, err := tx.Exec(ctx, "UPDATE credential SET data = $3, last_used_at = $4 WHERE id = $1 AND user_id = $2",
		cred.ID, user, cred, s.now())
	if err == nil && tag.RowsAffected() != 1 {
		return ErrLogin
	}
	return err
}

// BeginAccept starts the registration that an invitation allows. name is ignored for a recovery link,
// spaceName and timezone for anything but a new space.
func (s *Service) BeginAccept(ctx context.Context, token, name, spaceName, timezone string) (*protocol.CredentialCreation, string, error) {
	c := ceremony{Invitation: hashOf(token)}
	u := &user{id: uuid.NewV7()}
	err := s.read(ctx, func(tx pgx.Tx) error {
		i, err := s.peekInvitation(ctx, tx, c.Invitation)
		if err != nil {
			return err
		}
		if i.kind == "recovery" {
			// The old keys are about to be revoked: nothing to exclude.
			u.id = *i.user
			return tx.QueryRow(ctx, "SELECT name FROM app_user WHERE id = $1", u.id).Scan(&u.name)
		}
		if u.name, err = cleanName(name, "name"); err != nil {
			return err
		}
		if i.kind == "space" {
			c.SpaceName, c.Timezone, err = cleanSpace(spaceName, timezone)
		}
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return s.beginRegistration(ctx, kindAccept, u, c)
}

// FinishAccept consumes the invitation and creates, in one transaction, what it promised,
// with a session and ten recovery codes. created names the new space and its administrator, and is
// zero when the invitation made no space.
func (s *Service) FinishAccept(ctx context.Context, ceremonyToken string, response []byte, userAgent string) (session string, codes []string, created store.Who, err error) {
	c, err := s.takeCeremony(ctx, kindAccept, ceremonyToken, ErrCeremony)
	if err != nil {
		return "", nil, created, err
	}
	cred, err := s.verifyRegistration(c, response)
	if err != nil {
		return "", nil, created, err
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		i, err := s.consumeInvitation(ctx, tx, c.Invitation, nil)
		if err != nil {
			return err
		}
		if i.kind == "recovery" {
			if *i.user != c.User {
				return ErrInvitationUnusable
			}
			if err := revokeAll(ctx, tx, c.User); err != nil {
				return err
			}
			if err := voidRecoveryLinks(ctx, tx, c.User); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, "INSERT INTO app_user (id, name) VALUES ($1, $2)", c.User, c.Name); err != nil {
				return err
			}
			if i.kind == "space" {
				created.User = c.User
				created.Space, err = addSpace(ctx, tx, c.SpaceName, c.Timezone, c.User)
			} else {
				_, err = addMember(ctx, tx, *i.space, c.User, roleMember)
			}
			if err != nil {
				return err
			}
		}
		if err := s.addCredential(ctx, tx, c.User, cred, userAgent); err != nil {
			return err
		}
		if codes, err = replaceCodes(ctx, tx, c.User); err != nil {
			return err
		}
		if session, err = s.createSession(ctx, tx, c.User, userAgent, false, cred.ID); err != nil {
			return err
		}
		// Last, as it takes the lock of each family: a link of the operator leaves a line in each history.
		if i.kind == "recovery" {
			_, err = tx.Exec(ctx, "SELECT trace_recovery($1)", c.User)
		}
		return err
	})
	if err != nil {
		created = store.Who{}
	}
	return session, codes, created, err
}

// BeginLogin asks for any passkey of this site: nobody types a name.
func (s *Service) BeginLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error) {
	options, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	token, err := s.putCeremony(ctx, kindLogin, ceremony{Session: *session})
	return options, token, err
}

// FinishLogin opens a session for the owner of the key that answered.
func (s *Service) FinishLogin(ctx context.Context, ceremonyToken string, response []byte, userAgent string) (session string, err error) {
	c, err := s.takeCeremony(ctx, kindLogin, ceremonyToken, ErrLogin)
	if err != nil {
		return "", err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return "", ErrLogin
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		var found *user
		var failure error
		_, cred, err := s.wa.ValidatePasskeyLogin(func(rawID, handle []byte) (webauthn.User, error) {
			var owner uuid.UUID
			err := tx.QueryRow(ctx, "SELECT user_id FROM credential WHERE id = $1", rawID).Scan(&owner)
			if err == nil && bytes.Equal(owner[:], handle) {
				found, err = loadUser(ctx, tx, owner)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				failure = err
			}
			if found == nil {
				return nil, ErrLogin
			}
			return found, nil
		}, c.Session, parsed)
		if failure != nil {
			return failure
		}
		if err != nil {
			return ErrLogin
		}
		if err := s.updateCredential(ctx, tx, found.id, cred); err != nil {
			return err
		}
		session, err = s.createSession(ctx, tx, found.id, userAgent, false, cred.ID)
		return err
	})
	return session, err
}

// BeginReauth asks the signed-in person to prove again that they hold one of their keys.
func (s *Service) BeginReauth(ctx context.Context, sess Session) (*protocol.CredentialAssertion, string, error) {
	var u *user
	err := s.read(ctx, func(tx pgx.Tx) (err error) {
		u, err = loadUser(ctx, tx, sess.User)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	options, session, err := s.wa.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	token, err := s.putCeremony(ctx, kindReauth, ceremony{Session: *session, User: sess.User, SessionID: sess.ID})
	return options, token, err
}

// FinishReauth refreshes the verification of the session that began it.
func (s *Service) FinishReauth(ctx context.Context, sess Session, ceremonyToken string, response []byte) error {
	c, err := s.takeCeremony(ctx, kindReauth, ceremonyToken, ErrLogin)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil || c.SessionID != sess.ID || c.User != sess.User {
		return ErrLogin
	}
	return s.write(ctx, func(tx pgx.Tx) error {
		u, err := loadUser(ctx, tx, sess.User)
		if err != nil {
			return err
		}
		cred, err := s.wa.ValidateLogin(u, c.Session, parsed)
		if err != nil {
			return ErrLogin
		}
		if err := s.updateCredential(ctx, tx, u.id, cred); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE session SET verified_at = $2 WHERE id = $1", sess.ID, s.now())
		if err == nil && tag.RowsAffected() != 1 {
			return ErrNoSession
		}
		return err
	})
}

// BeginCredential starts the registration of one more key.
func (s *Service) BeginCredential(ctx context.Context, sess Session) (*protocol.CredentialCreation, string, error) {
	var u *user
	err := s.read(ctx, func(tx pgx.Tx) (err error) {
		u, err = loadUser(ctx, tx, sess.User)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return s.beginRegistration(ctx, kindCredential, u, ceremony{SessionID: sess.ID})
}

// FinishCredential adds the key, and lifts the limit of a session opened with a recovery code.
func (s *Service) FinishCredential(ctx context.Context, sess Session, ceremonyToken string, response []byte, userAgent string) error {
	c, err := s.takeCeremony(ctx, kindCredential, ceremonyToken, ErrCeremony)
	if err != nil {
		return err
	}
	if c.SessionID != sess.ID || c.User != sess.User {
		return ErrCeremony
	}
	cred, err := s.verifyRegistration(c, response)
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		// A limited session becomes a full one through this key, and ends with it.
		tag, err := tx.Exec(ctx, `UPDATE session SET limited = false,
			credential_id = CASE WHEN limited THEN $2 ELSE credential_id END WHERE id = $1`, sess.ID, cred.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNoSession
		}
		return s.addCredential(ctx, tx, sess.User, cred, userAgent)
	})
}
