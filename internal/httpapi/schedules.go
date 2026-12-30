package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

func (a *api) schedules(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Plan.Schedules(r.Context(), membership(r).who, terms.Date(r.URL.Query().Get("until")))
	a.reply(w, http.StatusOK, map[string]any{"schedules": list}, err)
}

func (a *api) createSchedule(w http.ResponseWriter, r *http.Request) {
	var body plan.ScheduleInput
	if !decode(w, r, &body) {
		return
	}
	s, err := a.ledger.Plan.CreateSchedule(r.Context(), membership(r).who, body)
	status := http.StatusCreated
	if s.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, s, err)
}

func (a *api) updateSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		version
		plan.ScheduleInput
	}
	id, ok := decodeVersioned(w, r, &body)
	if !ok {
		return
	}
	s, err := a.ledger.Plan.UpdateSchedule(r.Context(), membership(r).who, id, body.Version, body.ScheduleInput)
	a.reply(w, http.StatusOK, s, err)
}

func (a *api) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		version
		From terms.Date `json:"from"`
	}
	id, ok := decodeVersioned(w, r, &body)
	if !ok {
		return
	}
	a.reply(w, http.StatusNoContent, nil, a.ledger.Plan.DeleteSchedule(r.Context(), membership(r).who, id, body.Version, body.From))
}

func (a *api) setMinimum(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Minimum *money.Money `json:"minimum"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, http.StatusNoContent, nil, a.ledger.Accounts.SetMinimum(r.Context(), membership(r).who, id, body.Minimum))
}
