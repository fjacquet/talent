package httpapi

// The personal tokens of /mcp, from the settings of a signed-in person.

import (
	"net/http"
	"uuid"
)

// ifMCP makes a route answer like an unknown address while /mcp is off.
func (a *api) ifMCP(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.mcpOn {
			WriteProblem(w, http.StatusNotFound, "not_found", "")
			return
		}
		next(w, r)
	}
}

func (a *api) tokens(w http.ResponseWriter, r *http.Request) {
	list, err := a.auth.Tokens(r.Context(), session(r).User)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": list})
}

func (a *api) createToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string    `json:"name"`
		Space uuid.UUID `json:"space_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	token, line, err := a.auth.CreateToken(r.Context(), session(r), body.Space, body.Name)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "line": line})
}

func (a *api) revokeToken(w http.ResponseWriter, r *http.Request) {
	found := false
	if id, err := uuid.Parse(r.PathValue("id")); err == nil {
		if found, err = a.auth.RevokeToken(r.Context(), session(r).User, id); err != nil {
			a.fail(w, err)
			return
		}
	}
	if !found {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
