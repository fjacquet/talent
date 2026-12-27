package httpapi

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

type countedQuotes struct {
	noQuotes
	asked atomic.Int32
}

func (c *countedQuotes) History(context.Context, string, time.Time) (quotes.History, error) {
	c.asked.Add(1)
	return quotes.History{}, quotes.ErrFailed
}

// The reading of the accounts or of a position by who is signed in starts the quotes of the day.
func TestReadingStartsTheQuotes(t *testing.T) {
	for _, path := range []string{"/spaces/{space}/accounts", "/spaces/{space}/accounts/{joint}/portfolio", "/spaces/{space}/holdings/{jointHolding}"} {
		s := newStage(t, false)
		source := &countedQuotes{}
		s.ledger.Quotes = source
		var alice store.Who
		if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
			s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
			t.Fatal(err)
		}
		symbol := "HID2"
		if _, err := s.ledger.UpdateHolding(context.Background(), alice, uuid.MustParse(s.values["jointHolding"]),
			ledger.HoldingPatch{QuoteSymbol: &symbol}); err != nil {
			t.Fatal(err)
		}
		s.ledger.WaitQuotes()
		if source.asked.Load() != 0 {
			t.Fatal("asked before any reading")
		}
		res := s.clients[holder].do("GET", s.fill(path, holder), "")
		s.ledger.WaitQuotes()
		if res.Code != http.StatusOK || source.asked.Load() != 1 {
			t.Errorf("%s: %d, asked %d times", path, res.Code, source.asked.Load())
		}
	}
}
