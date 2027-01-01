package httpapi

// Who may call a route.

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

type contextKey int

const (
	sessionKey contextKey = iota
	memberKey
)

// member is the caller inside one space.
type member struct {
	who        store.Who
	name, role string
}

func session(r *http.Request) auth.Session {
	s, _ := r.Context().Value(sessionKey).(auth.Session)
	return s
}
func membership(r *http.Request) member { m, _ := r.Context().Value(memberKey).(member); return m }

func (a *api) limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.limiter.OnLimit(w, r, clientKey(r)) {
			WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
			return
		}
		next(w, r)
	}
}

// requireSession accepts any live session, limited or not.
func (a *api) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := a.cookie(r, sessionCookie)
		if token == "" {
			a.fail(w, auth.ErrNoSession)
			return
		}
		sess, err := a.auth.Authenticate(r.Context(), token)
		if err != nil {
			a.fail(w, err)
			return
		}
		if sess.Renewed {
			a.auth.SetCookie(w, token)
		}
		// An entry kept on a device says who typed it: under another session it writes nothing.
		if user := r.Header.Get("Talent-User"); user != "" && user != sess.User.String() {
			WriteProblem(w, http.StatusConflict, "other_user", "")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey, sess)))
	}
}

// requireUser also refuses a session opened with a recovery code that has no new key yet.
func (a *api) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return a.requireSession(func(w http.ResponseWriter, r *http.Request) {
		if session(r).Limited {
			WriteProblem(w, http.StatusForbidden, "passkey_required", "")
			return
		}
		next(w, r)
	})
}

// refusesVisitor answers a visitor of the demonstration that this is not for them.
func (a *api) refusesVisitor(w http.ResponseWriter, r *http.Request) bool {
	visitor := a.auth.Visitor(session(r).User)
	if visitor {
		WriteProblem(w, http.StatusForbidden, "demo_refused", "")
	}
	return visitor
}

// notVisitor is for what reaches beyond the books of the demonstration: another site, a paid service.
// It goes inside requireSession or requireUser.
func (a *api) notVisitor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.refusesVisitor(w, r) {
			next(w, r)
		}
	}
}

// requireRecent goes inside requireSession or requireUser. What it protects is closed to visitors.
func (a *api) requireRecent(next http.HandlerFunc) http.HandlerFunc {
	return a.notVisitor(a.requireRecentOrVisitor(next))
}

// requireRecentOrVisitor is requireRecent for what a visitor may show: it stays within their family.
func (a *api) requireRecentOrVisitor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.auth.Recent(session(r)) {
			WriteProblem(w, http.StatusForbidden, "reauth_required", "")
			return
		}
		next(w, r)
	}
}

// requireSpace lets members of {space} through. To anyone else the space does not exist.
func (a *api) requireSpace(next http.HandlerFunc) http.HandlerFunc {
	return a.requireUser(func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("space"))
		if err != nil || id == uuid.Nil() {
			WriteProblem(w, http.StatusNotFound, "not_found", "")
			return
		}
		m := member{who: store.Who{User: session(r).User, Space: id}}
		err = a.app.Read(r.Context(), m.who, func(tx pgx.Tx) error {
			return tx.QueryRow(r.Context(), `SELECT s.name, coalesce(m.role, '') FROM space s
				LEFT JOIN membership m ON m.space_id = s.id AND m.user_id = $2 WHERE s.id = $1`,
				id, m.who.User).Scan(&m.name, &m.role)
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			a.fail(w, err)
			return
		}
		// The role repeats what row-level security enforces: each right is checked twice. The tests
		// without the Go checks let an outsider through, to face the statements of the route.
		if m.role == "" && !a.ledger.SkipAccessChecks() {
			// A page still open on a deleted family says so, to its own people alone.
			gone, err := a.auth.Deleted(r.Context(), m.who.User, id)
			if err != nil {
				a.fail(w, err)
				return
			}
			if gone {
				WriteProblem(w, http.StatusGone, "space_deleted", "")
				return
			}
			WriteProblem(w, http.StatusNotFound, "not_found", "")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), memberKey, m)))
	})
}

// requireAdmin goes inside requireSpace.
func (a *api) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if membership(r).role != "admin" {
			a.fail(w, auth.ErrNotAdmin)
			return
		}
		next(w, r)
	}
}
