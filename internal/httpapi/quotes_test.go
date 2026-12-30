package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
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
		s.ledger.Securities.Quotes = source
		var alice store.Who
		if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
			s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
			t.Fatal(err)
		}
		symbol := "HID2"
		if _, err := s.ledger.Securities.UpdateHolding(context.Background(), alice, uuid.MustParse(s.values["jointHolding"]),
			securities.HoldingPatch{QuoteSymbol: &symbol}); err != nil {
			t.Fatal(err)
		}
		s.ledger.Securities.WaitQuotes()
		if source.asked.Load() != 0 {
			t.Fatal("asked before any reading")
		}
		res := s.clients[holder].do("GET", s.fill(path, holder), "")
		s.ledger.Securities.WaitQuotes()
		if res.Code != http.StatusOK || source.asked.Load() != 1 {
			t.Errorf("%s: %d, asked %d times", path, res.Code, source.asked.Load())
		}
	}
}

// Each search and each confirmation can make a request outside: 60 an hour and per person.
func TestQuotesAreRateLimited(t *testing.T) {
	s := newStage(t, false)
	c := s.clients[holder]
	path := s.fill("/spaces/{space}/holdings/{jointHolding}", holder)
	for i := range 30 {
		c.want(c.do("PATCH", path, `{"quote_symbol":"A`+strconv.Itoa(i)+`"}`), http.StatusOK)
		c.want(c.do("POST", path+"/quote-search", `{}`), http.StatusOK)
	}
	c.want(c.do("PATCH", path, `{"quote_symbol":"ONE"}`), http.StatusTooManyRequests)
	c.want(c.do("POST", path+"/quote-search", `{}`), http.StatusTooManyRequests)
	c.want(c.do("POST", s.fill("/spaces/{space}/accounts/{joint}/quote-search", holder), `{"query":"AAA"}`), http.StatusTooManyRequests)
	// What asks nothing outside is not counted.
	c.want(c.do("PATCH", path, `{"name":"Renamed"}`), http.StatusOK)
	s.ledger.Securities.WaitQuotes()
}

// An export brings no more chosen listings than a person may choose in an hour.
func TestRestoreLimitsTheListings(t *testing.T) {
	s := restorable(t)
	var alice store.Who
	if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	for i := range quoteRequests + 5 {
		symbol := "S" + strconv.Itoa(i)
		h, err := s.ledger.Securities.CreateHolding(context.Background(), alice, securities.Holding{ID: uuid.NewV7(),
			Account: uuid.MustParse(s.values["private"]), Name: symbol, Symbol: symbol, Nature: "security", Currency: "CHF"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ledger.Securities.UpdateHolding(context.Background(), alice, h.ID, securities.HoldingPatch{QuoteSymbol: &symbol}); err != nil {
			t.Fatal(err)
		}
	}
	other := newWorld(t)
	link, err := other.restore(s.export(t, holder, "fr"))
	if err != nil {
		t.Fatal(err)
	}
	other.register(link)
	if n := other.count("SELECT count(*) FROM talent.holding WHERE quote_symbol IS NOT NULL"); n != quoteRequests {
		t.Errorf("%d listings restored", n)
	}
}

type splitQuotes struct{ noQuotes }

func (splitQuotes) History(_ context.Context, symbol string, _ time.Time) (quotes.History, error) {
	return quotes.History{Listing: quotes.Listing{Symbol: symbol, Name: "Coin CHF", Exchange: "Example", Currency: "CHF", Crypto: true},
		Splits: []quotes.Split{{Day: "2026-03-09", Numerator: "4", Denominator: "1"}}}, nil
}

// The whole of a candidate, as the description of the API says it.
func TestSearchFromAnAccount(t *testing.T) {
	s := newStage(t, false)
	s.ledger.Securities.Quotes = splitQuotes{}
	c := s.clients[holder]
	res := c.do("POST", s.fill("/spaces/{space}/accounts/{joint}/quote-search", holder), `{"query":"AAA","day":"2026-03-01"}`)
	c.want(res, http.StatusOK)
	want := `{"candidates":[{"symbol":"AAA","name":"Coin","exchange":"Example","currency":"CHF","nature":"crypto","split":true}]}`
	if got := strings.TrimSpace(res.Body.String()); got != want {
		t.Errorf("answer %s", got)
	}
}

type searchedQuotes struct {
	noQuotes
	searched atomic.Int32
}

func (c *searchedQuotes) Search(context.Context, string) ([]string, error) {
	c.searched.Add(1)
	return nil, nil
}

// The reading of positions starts the choice of the listings; the reading of the accounts does not.
func TestReadingPositionsChoosesListings(t *testing.T) {
	for path, want := range map[string]int32{"/spaces/{space}/accounts": 0, "/spaces/{space}/accounts/{joint}/portfolio": 1,
		"/spaces/{space}/holdings/{jointHolding}": 1} {
		s := newStage(t, false)
		source := &searchedQuotes{}
		s.ledger.Securities.Quotes = source
		var alice store.Who
		if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
			s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
			t.Fatal(err)
		}
		isin := "CH0000000001"
		if _, err := s.ledger.Securities.UpdateHolding(context.Background(), alice, uuid.MustParse(s.values["jointHolding"]),
			securities.HoldingPatch{ISIN: &isin}); err != nil {
			t.Fatal(err)
		}
		// A listing is judged by a price of the books: without one nothing is searched.
		if err := s.ledger.Securities.SetPrice(context.Background(), alice, uuid.MustParse(s.values["jointHolding"]), "2026-02-02", "2"); err != nil {
			t.Fatal(err)
		}
		res := s.clients[holder].do("GET", s.fill(path, holder), "")
		s.ledger.Securities.WaitQuotes()
		if res.Code != http.StatusOK || source.searched.Load() != want {
			t.Errorf("%s: %d, searched %d times", path, res.Code, source.searched.Load())
		}
	}
}

// A holding with two recent prices says its move, which the description of the API must allow.
func TestHoldingSaysItsMove(t *testing.T) {
	s := newStage(t, false)
	c := s.clients[holder]
	var alice store.Who
	if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	// Yesterday and today, whatever the real day: an old price has no move.
	now := time.Now().UTC()
	for i, price := range []string{"2", "3"} {
		day := terms.Date(now.AddDate(0, 0, i-1).Format(time.DateOnly))
		if err := s.ledger.Securities.SetPrice(context.Background(), alice, uuid.MustParse(s.values["jointHolding"]), day, price); err != nil {
			t.Fatal(err)
		}
	}
	got := c.want(c.do("GET", s.fill("/spaces/{space}/holdings/{jointHolding}", holder), ""), http.StatusOK)
	if got["move"] == nil {
		t.Errorf("no move: %v", got)
	}
	s.ledger.Securities.WaitQuotes()
}
