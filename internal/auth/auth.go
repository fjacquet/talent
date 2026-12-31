// Package auth decides who someone is: invitations, passkeys, sessions and recovery codes.
// It works before any identity exists, with the talent_auth role.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	// The zones a family may name do not depend on the files of the image.
	_ "time/tzdata"
	"uuid"

	"github.com/alexedwards/scs/v2"
	"github.com/fjacquet/talent/internal/label"
	"github.com/fjacquet/talent/internal/store"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

// Error is a refusal that the API shows: an HTTP status and a code that the interface translates.
type Error struct {
	Status      int
	Code, Field string
}

func (e *Error) Error() string { return e.Code }

var (
	// Used, expired and unknown invitations answer the same.
	ErrInvitationUnusable = &Error{410, "invitation_unusable", ""}
	// Nothing tells whether a person or a key exists.
	ErrLogin         = &Error{401, "login_failed", ""}
	ErrCeremony      = &Error{401, "ceremony_failed", ""}
	ErrNoSession     = &Error{401, "unauthenticated", ""}
	ErrNotAdmin      = &Error{403, "admin_required", ""}
	ErrAlreadyMember = &Error{409, "already_member", ""}
	ErrHostNotSet    = &Error{503, "host_not_configured", ""}
	ErrNotFound      = &Error{404, "not_found", ""}
	// Without it the person could only come back through the operator.
	ErrLastCredential = &Error{409, "last_credential", ""}

	ErrNoUser = errors.New("no such user")
)

const (
	invitationTTL = 48 * time.Hour
	roleAdmin     = "admin"
	roleMember    = "member"
)

// Service is the sign-in logic. Operator fills the announcement shown before anyone
// registers (SEC-8): without them no space or member invitation is created.
type Service struct {
	Operator string
	Log      *slog.Logger
	// Demo lets anybody enter as the people of the demonstration family. See config.Config.
	Demo bool

	db     *store.Store
	origin string
	now    func() time.Time
	wa     *webauthn.WebAuthn
	// sessions is scs with our store, see store.go.
	sessions *scs.SessionManager
}

// New prepares the service on the talent_auth pool. The relying party is the host of origin.
func New(s *store.Store, origin string, now func() time.Time) (*Service, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: "Talent",
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			RequireResidentKey: protocol.ResidentKeyRequired(),
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, err
	}
	service := &Service{Log: slog.Default(), db: s, origin: origin, now: now, wa: wa}
	service.sessions = service.newSessions()
	return service, nil
}

// Local reports a server that is only reached from its own machine, without TLS.
func (s *Service) Local() bool { return strings.HasPrefix(s.origin+":", "http://localhost:") }

// Now is the clock of the service.
func (s *Service) Now() time.Time { return s.now() }

func (s *Service) write(ctx context.Context, fn func(pgx.Tx) error) error {
	return s.db.Write(ctx, store.Who{}, fn)
}

func (s *Service) read(ctx context.Context, fn func(pgx.Tx) error) error {
	return s.db.Read(ctx, store.Who{}, fn)
}

// newToken is 32 random bytes; the database only ever holds their hash.
func newToken() (token string, hash []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashOf(token)
}

func hashOf(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func cleanName(s, field string) (string, error) {
	s, ok := label.Clean(s)
	if !ok {
		return "", &Error{400, "invalid_request", field}
	}
	return s, nil
}

func cleanSpace(name, timezone string) (string, string, error) {
	name, err := cleanName(name, "space_name")
	if err != nil {
		return "", "", err
	}
	// "Local" is the server's own zone, which says nothing about the family.
	if _, err := time.LoadLocation(timezone); err != nil || timezone == "" || timezone == "Local" {
		return "", "", &Error{400, "invalid_request", "timezone"}
	}
	return name, timezone, nil
}

type invitation struct {
	kind        string
	space, user *uuid.UUID
}

// A member invitation is only good while its author administers the space, and the space is there.
const usable = ` token_hash = $1 AND used_at IS NULL AND expires_at > $2
	AND NOT EXISTS (SELECT FROM space d WHERE d.id = i.space_id AND d.deleted_at IS NOT NULL)
	AND (kind <> 'member' OR EXISTS (SELECT FROM membership m
		WHERE m.space_id = i.space_id AND m.user_id = i.created_by AND m.role = 'admin'))`

func (s *Service) findInvitation(ctx context.Context, tx pgx.Tx, sql string, hash []byte) (invitation, error) {
	var i invitation
	err := tx.QueryRow(ctx, sql, hash, s.now()).Scan(&i.kind, &i.space, &i.user)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, ErrInvitationUnusable
	}
	return i, err
}

func (s *Service) peekInvitation(ctx context.Context, tx pgx.Tx, hash []byte) (invitation, error) {
	return s.findInvitation(ctx, tx, "SELECT kind, space_id, user_id FROM invitation i WHERE"+usable, hash)
}

// consumeInvitation is atomic: of two concurrent calls, the second waits and then finds it used.
// joiner is the person joining with their own account, nil for a new one. Someone removed since a
// member link was made does not come back through it, and leaves it to whom it was meant for.
func (s *Service) consumeInvitation(ctx context.Context, tx pgx.Tx, hash []byte, joiner *uuid.UUID) (invitation, error) {
	var removed bool
	if err := tx.QueryRow(ctx, "SELECT hold_invitation($1, $2)", hash, joiner).Scan(&removed); err != nil {
		return invitation{}, err
	}
	if removed {
		return invitation{}, ErrInvitationUnusable
	}
	return s.findInvitation(ctx, tx, "UPDATE invitation i SET used_at = $2 WHERE"+usable+" RETURNING kind, space_id, user_id", hash)
}

// invite stores a new invitation and returns its link. The token goes in the fragment,
// so that it never reaches a server log.
func (s *Service) invite(ctx context.Context, tx pgx.Tx, kind string, space, by, user *uuid.UUID) (string, time.Time, error) {
	now := s.now()
	if _, err := tx.Exec(ctx, "DELETE FROM invitation WHERE expires_at <= $1", now); err != nil {
		return "", time.Time{}, err
	}
	token, hash := newToken()
	expires := now.Add(invitationTTL)
	_, err := tx.Exec(ctx, `INSERT INTO invitation (token_hash, kind, space_id, created_by, user_id, expires_at, after_seq)
		VALUES ($1, $2, $3, $4, $5, $6, (SELECT last_seq FROM space WHERE id = $3))`, hash, kind, space, by, user, expires)
	return s.origin + "/invitation#" + token, expires, err
}

func (s *Service) hostSet() error {
	if s.Operator == "" {
		return fmt.Errorf("TALENT_OPERATOR must be set: %w", ErrHostNotSet)
	}
	return nil
}

// InviteSpace returns a link that creates a new space. Only the operator calls it.
func (s *Service) InviteSpace(ctx context.Context) (link string, err error) {
	if err := s.hostSet(); err != nil {
		return "", err
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		link, _, err = s.invite(ctx, tx, "space", nil, nil, nil)
		return err
	})
	return link, err
}

// InviteMember returns a link into space, if the person of sess administers it.
func (s *Service) InviteMember(ctx context.Context, space uuid.UUID, sess Session) (link string, expires time.Time, err error) {
	if err := s.hostSet(); err != nil {
		return "", expires, err
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		if err := requireAdmin(ctx, tx, space, sess.User); err != nil {
			return err
		}
		var err error
		link, expires, err = s.invite(ctx, tx, "member", &space, &sess.User, nil)
		return err
	})
	return link, expires, err
}

func requireAdmin(ctx context.Context, tx pgx.Tx, space, user uuid.UUID) error {
	var admin bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM membership WHERE space_id = $1 AND user_id = $2 AND role = $3)",
		space, user, roleAdmin).Scan(&admin)
	if err == nil && !admin {
		return ErrNotAdmin
	}
	return err
}

// PendingInvitation is a member invitation still good to use. Its id is the hash of the token, which
// gives the token back to nobody.
type PendingInvitation struct {
	ID      string    `json:"id"`
	Expires time.Time `json:"expires_at"`
}

// Invitations lists the pending member invitations of space, for its administrators.
func (s *Service) Invitations(ctx context.Context, space, admin uuid.UUID) (list []PendingInvitation, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		if err := requireAdmin(ctx, tx, space, admin); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT encode(token_hash, 'hex'), expires_at FROM invitation i
			WHERE kind = 'member' AND space_id = $1 AND used_at IS NULL AND expires_at > $2
			AND EXISTS (SELECT FROM membership m WHERE m.space_id = i.space_id AND m.user_id = i.created_by AND m.role = 'admin')
			ORDER BY expires_at, token_hash`, space, s.now())
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PendingInvitation])
		return err
	})
	return list, err
}

// Withdraw makes a pending member invitation of space useless.
func (s *Service) Withdraw(ctx context.Context, space uuid.UUID, sess Session, id string) error {
	return s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		if err := requireAdmin(ctx, tx, space, sess.User); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM invitation WHERE kind = 'member' AND space_id = $1
			AND encode(token_hash, 'hex') = $2 AND used_at IS NULL`, space, id)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		return err
	})
}

// Announcement is what a person reads before registering.
type Announcement struct {
	Kind      string `json:"kind"`
	Operator  string `json:"operator"`
	SpaceName string `json:"space_name,omitempty"`
}

// Inspect describes an invitation without consuming it.
func (s *Service) Inspect(ctx context.Context, token string) (a Announcement, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		i, err := s.peekInvitation(ctx, tx, hashOf(token))
		if err != nil {
			return err
		}
		a = Announcement{Kind: i.kind, Operator: s.Operator}
		if i.space != nil {
			return tx.QueryRow(ctx, "SELECT name FROM space WHERE id = $1", i.space).Scan(&a.SpaceName)
		}
		return nil
	})
	return a, err
}

func addSpace(ctx context.Context, tx pgx.Tx, name, timezone string, admin uuid.UUID) (uuid.UUID, error) {
	id := uuid.NewV7()
	if _, err := tx.Exec(ctx, "INSERT INTO space (id, name, timezone) VALUES ($1, $2, $3)", id, name, timezone); err != nil {
		return id, err
	}
	_, err := addMember(ctx, tx, id, admin, roleAdmin)
	return id, err
}

// addMember reports false when the person is already a member, whose role stays.
func addMember(ctx context.Context, tx pgx.Tx, space, user uuid.UUID, role string) (bool, error) {
	tag, err := tx.Exec(ctx, "INSERT INTO membership (space_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		space, user, role)
	return tag.RowsAffected() == 1, err
}

// Join lets someone who already has an account accept a space or member invitation,
// with no new key (ESP-4: one person, several spaces). created says that the space is new.
func (s *Service) Join(ctx context.Context, sess Session, token, spaceName, timezone string) (space uuid.UUID, created bool, err error) {
	user := sess.User
	already := false
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		// Any error below rolls the consumption back.
		i, err := s.consumeInvitation(ctx, tx, hashOf(token), &user)
		if err != nil {
			return err
		}
		switch i.kind {
		case "space":
			name, zone, err := cleanSpace(spaceName, timezone)
			if err != nil {
				return err
			}
			created = true
			space, err = addSpace(ctx, tx, name, zone, user)
			return err
		case "member":
			space = *i.space
			// Committed all the same: a link that has been answered must not work after a removal.
			added, err := addMember(ctx, tx, space, user, roleMember)
			already = !added
			return err
		}
		return ErrInvitationUnusable
	})
	if err == nil && already {
		err = ErrAlreadyMember
	}
	return space, created && err == nil, err
}

// CreateSpace makes one more space for someone who administers one already: who hosts the server let that
// person in as the head of a family, while a mere member was let in by another.
func (s *Service) CreateSpace(ctx context.Context, sess Session, name, timezone string) (space uuid.UUID, err error) {
	name, zone, err := cleanSpace(name, timezone)
	if err != nil {
		return space, err
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		var admin bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM membership m JOIN space s ON s.id = m.space_id
			WHERE m.user_id = $1 AND m.role = 'admin' AND s.deleted_at IS NULL)`, sess.User).Scan(&admin); err != nil {
			return err
		}
		if !admin {
			return ErrNotAdmin
		}
		space, err = addSpace(ctx, tx, name, zone, sess.User)
		return err
	})
	return space, err
}

// Space is one of the spaces of a person.
type Space struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
	// LastBackup is for the administrators of the family alone, and absent where no backup was ever made.
	LastBackup *time.Time `json:"last_backup_at,omitempty"`
}

// Profile is what a person sees of their own account.
type Profile struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Spaces        []Space   `json:"spaces"`
	RecoveryCodes int       `json:"recovery_codes_left"`
	// Color is one of colors: the look of the app, the same on every device of the person.
	Color string `json:"color"`
	// SituationCurrency is the one currency of the situation on the home page, empty for each by itself.
	SituationCurrency string `json:"situation_currency,omitempty"`
	// Deleted are the families that were theirs and can still be taken back.
	Deleted []DeletedSpace `json:"deleted_spaces"`
}

// The palettes of the app, as the check on app_user.color and the style sheet name them.
var colors = []string{"green", "blue", "plum", "terracotta", "slate"}

// SetColor keeps the colour that user chose. The user must come from a session.
func (s *Service) SetColor(ctx context.Context, user uuid.UUID, color string) error {
	if !slices.Contains(colors, color) {
		return &Error{http.StatusBadRequest, "invalid_request", "color"}
	}
	return s.write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE app_user SET color = $2 WHERE id = $1", user, color)
		return err
	})
}

// situationCurrencies are those offered: the reference rates always have them.
var situationCurrencies = []string{"CHF", "EUR", "USD", "GBP"}

// SetSituationCurrency keeps the one currency in which user sees their situation; empty is each by itself. The
// user must come from a session.
func (s *Service) SetSituationCurrency(ctx context.Context, user uuid.UUID, currency string) error {
	if currency != "" && !slices.Contains(situationCurrencies, currency) {
		return &Error{http.StatusBadRequest, "invalid_request", "situation_currency"}
	}
	return s.write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE app_user SET situation_currency = nullif($2, '') WHERE id = $1", user, currency)
		return err
	})
}

// Me returns the profile of user. The user must come from a session.
func (s *Service) Me(ctx context.Context, user uuid.UUID) (p Profile, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		p.ID = user
		err := tx.QueryRow(ctx, `SELECT name, color, coalesce(situation_currency, ''), (SELECT count(*) FROM recovery_code WHERE user_id = $1)
			FROM app_user WHERE id = $1`, user).Scan(&p.Name, &p.Color, &p.SituationCurrency, &p.RecoveryCodes)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT s.id, s.name, m.role, CASE WHEN m.role = 'admin' THEN (SELECT at FROM last_backup) END
			FROM membership m JOIN space s ON s.id = m.space_id
			WHERE m.user_id = $1 AND s.deleted_at IS NULL ORDER BY s.name, s.id`, user)
		if err != nil {
			return err
		}
		if p.Spaces, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Space]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT s.id, s.name, s.deleted_at,
			CASE WHEN m.role = 'admin' THEN s.deleted_at + interval '720 hours' END
			FROM membership m JOIN space s ON s.id = m.space_id
			WHERE m.user_id = $1 AND s.deleted_at IS NOT NULL ORDER BY s.deleted_at, s.id`, user)
		if err != nil {
			return err
		}
		p.Deleted, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DeletedSpace])
		return err
	})
	return p, err
}
