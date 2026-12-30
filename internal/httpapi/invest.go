package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// The positions of the accounts of securities, their movements and their prices.

func (a *api) portfolio(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.positions(w, r, &id)
	}
}

func (a *api) allPositions(w http.ResponseWriter, r *http.Request) { a.positions(w, r, nil) }

func (a *api) positions(w http.ResponseWriter, r *http.Request, account *uuid.UUID) {
	out, err := a.ledger.Portfolio(r.Context(), membership(r).who, account)
	a.reply(w, http.StatusOK, out, err)
	a.positionsRead(r, err)
}

func (a *api) holding(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := a.ledger.HoldingDetail(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, out, err)
		a.positionsRead(r, err)
	}
}

func (a *api) createHolding(w http.ResponseWriter, r *http.Request) {
	var body ledger.Holding
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.CreateHolding(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, out, err)
}

func (a *api) updateHolding(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.HoldingPatch
	if !ok || !decode(w, r, &body) {
		return
	}
	// A listing that is chosen is asked at once.
	if body.QuoteSymbol != nil && a.quoting.OnLimit(w, r, membership(r).who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	out, err := a.ledger.UpdateHolding(r.Context(), membership(r).who, id, body)
	a.reply(w, http.StatusOK, out, err)
	a.quotesDue(err)
}

// quotesDue starts the search for the quotes of the day, once a reading of a signed-in person was
// answered. The answer never waits for it.
func (a *api) quotesDue(err error) {
	if err == nil {
		a.ledger.RefreshQuotes()
	}
}

// positionsRead also starts, after a reading of positions, the choice of the listings that nobody chose.
func (a *api) positionsRead(r *http.Request, err error) {
	a.quotesDue(err)
	if err == nil {
		a.ledger.ChooseQuotes(membership(r).who)
	}
}

// searchQuotes asks the source for the listings of a holding. The symbol typed is in the body: the
// address of a request is logged by proxies.
func (a *api) searchQuotes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Symbol string `json:"symbol"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	who := membership(r).who
	if a.quoting.OnLimit(w, r, who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	out, err := a.ledger.SuggestQuotes(r.Context(), who, id, body.Symbol)
	a.reply(w, http.StatusOK, out, err)
}

// findListings asks the source for the listings of a symbol, from an account that may hold nothing of it
// yet. As for searchQuotes, what is typed is in the body.
func (a *api) findListings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Query string      `json:"query"`
		Day   ledger.Date `json:"day"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	who := membership(r).who
	if a.quoting.OnLimit(w, r, who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	out, err := a.ledger.FindListings(r.Context(), who, id, body.Query, body.Day)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) deleteHolding(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.DeleteHolding(r.Context(), membership(r).who, id))
	}
}

func (a *api) setPrice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Day   ledger.Date `json:"day"`
		Price string      `json:"price"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	if body.Price == "" {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "price")
		return
	}
	a.reply(w, 0, nil, a.ledger.SetPrice(r.Context(), membership(r).who, id, body.Day, body.Price))
}

func (a *api) deletePrice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Day ledger.Date `json:"day"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.SetPrice(r.Context(), membership(r).who, id, body.Day, ""))
}

func (a *api) importPrices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.ImportPrices(r.Context(), membership(r).who, body.Data)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) createTrade(w http.ResponseWriter, r *http.Request) {
	var body ledger.TradeInput
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.CreateTrade(r.Context(), membership(r).who, body)
	status := http.StatusCreated
	if out.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, out, err)
}

func (a *api) updateTrade(w http.ResponseWriter, r *http.Request) {
	var body struct {
		version
		ledger.TradeInput
	}
	id, ok := decodeVersioned(w, r, &body)
	if !ok {
		return
	}
	out, err := a.ledger.UpdateTrade(r.Context(), membership(r).who, id, body.Version, body.TradeInput)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) deleteTrade(w http.ResponseWriter, r *http.Request) {
	if id, v, ok := versioned(w, r); ok {
		a.reply(w, 0, nil, a.ledger.DeleteTrade(r.Context(), membership(r).who, id, v))
	}
}

func (a *api) transitionTrade(w http.ResponseWriter, r *http.Request) {
	if id, v, ok := versioned(w, r); ok {
		out, err := a.ledger.TransitionTrade(r.Context(), membership(r).who, id, v, r.PathValue("action"))
		a.reply(w, http.StatusOK, out, err)
	}
}
