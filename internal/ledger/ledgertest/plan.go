package ledgertest

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

// Exported is talent.json of the export of who.
func (b Book) Exported(who store.Who) string {
	b.T.Helper()
	var out bytes.Buffer
	b.Must(b.Export.Export(ctx, who, "fr", &out))
	z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	b.Must(err)
	f, err := z.Open("talent.json")
	b.Must(err)
	text, err := io.ReadAll(f)
	b.Must(err)
	return string(text)
}

// Clocked is a book whose day the test chooses.
func Clocked(t *testing.T, day string) (Book, func(string)) {
	db := testdb.New(t)
	var now time.Time
	at := func(d string) {
		x, err := time.Parse(time.DateOnly, d)
		if err != nil {
			t.Fatal(err)
		}
		now = x.Add(11 * time.Hour)
	}
	at(day)
	return Book{t, db, ledger.New(db.App, func() time.Time { return now }), testdb.Seed(t, db)}, at
}

// Rent is a monthly series of -100 CHF in Food on account, from start.
func (b Book) Rent(account uuid.UUID, start string) plan.ScheduleInput {
	return plan.ScheduleInput{ID: uuid.NewV7(), Account: account,
		Template: plan.Template{Amount: Amount("CHF", "-100.00"), Payee: "Landlord",
			Splits: []entries.SplitInput{{Category: &b.Food, Amount: Amount("CHF", "-100.00")}}},
		Rule: plan.Rule{Every: 1, Unit: "month", Start: terms.Date(start)}}
}

func (b Book) Series(who store.Who, in plan.ScheduleInput) plan.Schedule {
	b.T.Helper()
	s, err := b.Plan.CreateSchedule(ctx, who, in)
	b.Must(err)
	return s
}

// Occurrences are the operations of an account, oldest first, as "day state amount".
func (b Book) Occurrences(who store.Who, account uuid.UUID) (list []entries.Operation, text []string) {
	b.T.Helper()
	page, err := b.Entries.ListOperations(ctx, who, entries.ListFilter{Account: &account, Limit: 200})
	b.Must(err)
	list = page.Operations
	slices.Reverse(list)
	for _, o := range list {
		text = append(text, string(*o.OperatedOn)+" "+o.State+" "+o.Amount.String())
	}
	return list, text
}
