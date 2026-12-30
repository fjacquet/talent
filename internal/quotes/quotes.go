// Package quotes asks Yahoo Finance for the symbols and the daily closes of securities and crypto. The
// service is unofficial: it may change or refuse at any time, so what uses it only needs Source.
//
// What leaves is a symbol, an ISIN or a day, and nothing else: no cookie, two fixed hosts. The second is
// OpenFIGI, a public directory, which gets only an ISIN that Yahoo Finance does not know.
package quotes

import (
	"bytes"
	"cmp"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/logo"
)

// The errors say nothing of what was asked: they are logged.
var (
	// ErrRefused: too many requests, or the service is down. Nothing more is to be asked for a day.
	ErrRefused = errors.New("quotes_refused")
	// ErrFailed: no answer that can be read for this one.
	ErrFailed = errors.New("quotes_failed")
)

// Listing is one quotation of a security: the same one may have several, in several currencies.
type Listing struct {
	Symbol, Name, Exchange, Currency string
	Crypto                           bool
}

// Close is the price of one unit at the end of a day, as it was that day.
type Close struct {
	Day, Price string
}

// History is a listing and its closes, oldest first, with the splits of the same days.
type History struct {
	Listing
	Closes []Close
	Splits []Split
}

// Split turns Denominator units into Numerator new ones from Day on.
type Split struct {
	Day, Numerator, Denominator string
}

// Source is what the program needs of a supplier of quotes.
type Source interface {
	// Search gives the symbols that answer to an ISIN or a symbol.
	Search(ctx context.Context, query string) ([]string, error)
	// History gives the closes of symbol from a day on.
	History(ctx context.Context, symbol string, from time.Time) (History, error)
}

const (
	host      = "query1.finance.yahoo.com"
	directory = "api.openfigi.com"
	// maxBytes holds decades of daily prices.
	maxBytes = 8 << 20
	budget   = 10 * time.Second
	pause    = time.Second
)

// minor are the hundredths that some exchanges quote in, and their currency.
var minor = map[string]string{"GBp": "GBP", "GBX": "GBP", "ZAc": "ZAR", "ILA": "ILS"}

var isin = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}[0-9]$`)

// places are the exchanges of the directory whose symbols the source knows too, with its suffix, in the
// order to try.
var places = []struct{ code, suffix string }{{"SE", ".SW"}, {"GY", ".DE"}, {"NA", ".AS"}, {"FP", ".PA"}, {"IM", ".MI"},
	{"LN", ".L"}, {"US", ""}}

// Client is the Source of the server. Its fields are seams for the tests of this package: the zero
// value is what the server uses.
type Client struct {
	host    string
	control logo.Control
	route   func(address string) string
	roots   *x509.CertPool
	pause   time.Duration

	// One request at a time, a pause apart.
	mu   sync.Mutex
	last time.Time
}

func (c *Client) client() *http.Client {
	return &http.Client{
		// The guard of the logos, no cookie jar, no redirect.
		Transport:     logo.Transport(c.control, c.route, c.roots, nil),
		CheckRedirect: func(*http.Request, []*http.Request) error { return ErrFailed },
	}
}

// get asks the source of the quotes.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := url.URL{Scheme: "https", Host: cmp.Or(c.host, host), Path: path, RawQuery: query.Encode()}
	return c.ask(ctx, http.MethodGet, u.String(), nil, out)
}

// ask reads one JSON answer into out, after its turn.
func (c *Client) ask(ctx context.Context, method, address string, body []byte, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-time.After(time.Until(c.last.Add(cmp.Or(c.pause, pause)))):
	case <-ctx.Done():
		return ErrFailed
	}
	defer func() { c.last = time.Now() }()
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return ErrFailed
	}
	r.Header.Set("User-Agent", "Mozilla/5.0 (compatible)")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client().Do(r)
	if err != nil {
		return ErrFailed
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return ErrRefused
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if res.StatusCode != http.StatusOK || err != nil || len(b) > maxBytes || json.Unmarshal(b, out) != nil {
		return ErrFailed
	}
	return nil
}

// Search gives the symbols that the service finds for query, its best first. It does not know every ISIN,
// even of what it quotes: the directory is asked for those.
func (c *Client) Search(ctx context.Context, query string) ([]string, error) {
	var answer struct {
		Quotes []struct {
			Symbol string `json:"symbol"`
		} `json:"quotes"`
	}
	err := c.get(ctx, "/v1/finance/search", url.Values{"q": {query}, "newsCount": {"0"}}, &answer)
	var out []string
	for _, q := range answer.Quotes {
		if q.Symbol != "" {
			out = append(out, q.Symbol)
		}
	}
	if err == nil && len(out) == 0 && isin.MatchString(query) {
		return c.lookUp(ctx, query)
	}
	return out, err
}

// lookUp gives the symbols that the directory has for an ISIN. Its refusal is not one of the source of the
// quotes: it is a plain failure, which stops nothing else.
func (c *Client) lookUp(ctx context.Context, code string) (out []string, err error) {
	var answer []struct {
		Data []struct{ Ticker, ExchCode string }
	}
	body, err := json.Marshal([]map[string]string{{"idType": "ID_ISIN", "idValue": code}})
	if err != nil || c.ask(ctx, http.MethodPost, "https://"+cmp.Or(c.host, directory)+"/v3/mapping", body, &answer) != nil {
		return nil, ErrFailed
	}
	for _, p := range places {
		for _, a := range answer {
			for _, d := range a.Data {
				if s := d.Ticker + p.suffix; d.ExchCode == p.code && d.Ticker != "" && !slices.Contains(out, s) {
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}

// History asks for the closes of symbol from a day on, with the splits of the same answer.
func (c *Client) History(ctx context.Context, symbol string, from time.Time) (History, error) {
	var answer struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Currency, Symbol, ExchangeName, FullExchangeName, LongName, ShortName string
					InstrumentType                                                        string
					GMTOffset                                                             int64
					PriceHint                                                             int
				}
				Timestamp []int64
				Events    struct {
					Splits map[string]struct {
						Date                   int64
						Numerator, Denominator json.Number
					}
				}
				Indicators struct {
					Quote []struct{ Close []*json.Number }
				}
			}
		}
	}
	err := c.get(ctx, "/v8/finance/chart/"+symbol, url.Values{"period1": {strconv.FormatInt(from.Unix(), 10)},
		"period2": {strconv.FormatInt(time.Now().Unix(), 10)}, "interval": {"1d"}, "events": {"split"}}, &answer)
	if err != nil {
		return History{}, err
	}
	if len(answer.Chart.Result) == 0 {
		return History{}, ErrFailed
	}
	r := answer.Chart.Result[0]
	m := r.Meta
	if m.Symbol != "" && !strings.EqualFold(m.Symbol, symbol) {
		return History{}, ErrFailed
	}
	out := History{Listing: Listing{Symbol: symbol, Name: cmp.Or(m.LongName, m.ShortName),
		Exchange: cmp.Or(m.FullExchangeName, m.ExchangeName), Currency: m.Currency,
		Crypto: m.InstrumentType == "CRYPTOCURRENCY"}}
	decimals, hundredths := min(max(m.PriceHint, 4), invest.PriceDecimals-2), false
	if currency, ok := minor[m.Currency]; ok {
		out.Currency, hundredths, decimals = currency, true, decimals+2
	}
	day := func(at int64) string { return time.Unix(at+m.GMTOffset, 0).UTC().Format(time.DateOnly) }
	// The splits first: every close is corrected for those after it.
	type split struct {
		day  string
		n, d *big.Rat
	}
	var splits []split
	for _, s := range r.Events.Splits {
		n, ok1 := new(big.Rat).SetString(s.Numerator.String())
		d, ok2 := new(big.Rat).SetString(s.Denominator.String())
		if !ok1 || !ok2 || n.Sign() <= 0 || d.Sign() <= 0 {
			return History{}, ErrFailed
		}
		splits = append(splits, split{day(s.Date), n, d})
	}
	slices.SortFunc(splits, func(a, b split) int { return strings.Compare(a.day, b.day) })
	for _, s := range splits {
		out.Splits = append(out.Splits, Split{s.day, invest.Text(s.n), invest.Text(s.d)})
	}
	if len(r.Indicators.Quote) == 0 {
		return out, nil
	}
	closes := r.Indicators.Quote[0].Close
	for i, at := range r.Timestamp {
		if i >= len(closes) || closes[i] == nil {
			continue
		}
		price, ok := new(big.Rat).SetString(closes[i].String())
		if !ok {
			continue
		}
		// The history is corrected for the splits that came after a day: take them back out.
		for _, s := range splits {
			if s.day > day(at) {
				price.Mul(price, s.n).Quo(price, s.d)
			}
		}
		if hundredths {
			price.Quo(price, big.NewRat(100, 1))
		}
		// The source gives floating point: what is beyond its decimals is noise.
		price.SetString(price.FloatString(decimals))
		if price.Sign() <= 0 {
			continue
		}
		next := Close{day(at), invest.Text(price)}
		if n := len(out.Closes); n > 0 && out.Closes[n-1].Day >= next.Day {
			// The running day comes twice: the last value wins.
			out.Closes = slices.DeleteFunc(out.Closes, func(x Close) bool { return x.Day == next.Day })
		}
		out.Closes = append(out.Closes, next)
	}
	return out, nil
}
