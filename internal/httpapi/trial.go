package httpapi

// Disposable trial: does an installed web app on iPhone keep its storage? To be deleted afterwards.

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"uuid"
)

const (
	trialCookie  = "__Host-talent-essai"
	trialMaxAge  = 30 * 24 * 60 * 60
	trialMaxAdds = 1000
	trialMaxText = 200
	trialMaxBody = 4096
)

// trial keeps only the ids, in memory: a restart forgets everything.
type trial struct {
	mu    sync.Mutex
	seen  map[string]map[uuid.UUID]bool // by visitor
	total int
}

func registerTrial(mux *http.ServeMux, enabled bool) {
	// Without this the interface would answer 200 for these paths.
	mux.HandleFunc("/essai/api/", func(w http.ResponseWriter, _ *http.Request) {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
	})
	if !enabled {
		return
	}
	t := &trial{seen: map[string]map[uuid.UUID]bool{}}
	mux.HandleFunc("GET /essai/api/etat", func(w http.ResponseWriter, r *http.Request) {
		visitor, since := trialVisitor(w, r)
		t.mu.Lock()
		received := len(t.seen[visitor])
		t.mu.Unlock()
		writeTrialState(w, since, received)
	})
	mux.HandleFunc("POST /essai/api/ajouts", t.add)
}

func (t *trial) add(w http.ResponseWriter, r *http.Request) {
	var item struct{ ID, Text string }
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, trialMaxBody))
	err := body.Decode(&item)
	id, idErr := uuid.Parse(item.ID)
	// The second Decode reads to the end, so that padding after the object counts against the limit.
	if err != nil || body.Decode(&struct{}{}) != io.EOF || idErr != nil || utf8.RuneCountInString(item.Text) > trialMaxText {
		WriteProblem(w, http.StatusBadRequest, "invalid_item", "")
		return
	}
	visitor, since := trialVisitor(w, r)
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.seen[visitor][id] {
		if t.total >= trialMaxAdds {
			WriteProblem(w, http.StatusInsufficientStorage, "trial_full", "")
			return
		}
		if t.seen[visitor] == nil {
			t.seen[visitor] = map[uuid.UUID]bool{}
		}
		t.seen[visitor][id] = true
		t.total++
	}
	writeTrialState(w, since, len(t.seen[visitor]))
}

// trialVisitor reads the "<id>.<unix seconds>" cookie, or sets one. since is nil when none was sent.
// An existing cookie is never renewed: whether it survives is what the trial measures.
func trialVisitor(w http.ResponseWriter, r *http.Request) (visitor string, since *time.Time) {
	if c, err := r.Cookie(trialCookie); err == nil {
		id, created, _ := strings.Cut(c.Value, ".")
		if seconds, err := strconv.ParseInt(created, 10, 64); err == nil && id != "" && len(id) <= 64 {
			at := time.Unix(seconds, 0).UTC()
			return id, &at
		}
	}
	visitor = rand.Text()
	http.SetCookie(w, &http.Cookie{
		Name: trialCookie, Value: visitor + "." + strconv.FormatInt(time.Now().Unix(), 10),
		Path: "/", MaxAge: trialMaxAge, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	return visitor, nil
}

func writeTrialState(w http.ResponseWriter, since *time.Time, received int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		CookieSince *time.Time `json:"cookieSince"`
		Received    int        `json:"received"`
	}{since, received})
}
