package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
)

func (a *api) schedules(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Schedules(r.Context(), membership(r).who, ledger.Date(r.URL.Query().Get("until")))
	a.reply(w, http.StatusOK, map[string]any{"schedules": list}, err)
}

func (a *api) createSchedule(w http.ResponseWriter, r *http.Request) {
	var body ledger.ScheduleInput
	if !decode(w, r, &body) {
		return
	}
	s, err := a.ledger.CreateSchedule(r.Context(), membership(r).who, body)
	status := http.StatusCreated
	if s.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, s, err)
}

func (a *api) updateSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		version
		ledger.ScheduleInput
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	if body.Version < 1 {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "version")
		return
	}
	s, err := a.ledger.UpdateSchedule(r.Context(), membership(r).who, id, body.Version, body.ScheduleInput)
	a.reply(w, http.StatusOK, s, err)
}

func (a *api) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		version
		From ledger.Date `json:"from"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	if body.Version < 1 {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "version")
		return
	}
	a.reply(w, http.StatusNoContent, nil, a.ledger.DeleteSchedule(r.Context(), membership(r).who, id, body.Version, body.From))
}

func (a *api) setMinimum(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Minimum *money.Money `json:"minimum"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, http.StatusNoContent, nil, a.ledger.SetMinimum(r.Context(), membership(r).who, id, body.Minimum))
}
