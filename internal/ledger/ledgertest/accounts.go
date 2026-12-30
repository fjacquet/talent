package ledgertest

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) Accounts(who store.Who) ledger.Accounts {
	b.T.Helper()
	list, err := b.ListAccounts(ctx, who)
	b.Must(err)
	return list
}

func Find(t *testing.T, list ledger.Accounts, id uuid.UUID) ledger.Account {
	t.Helper()
	for _, a := range list.Accounts {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("account %s is not listed", id)
	return ledger.Account{}
}

func Totals(list ledger.Accounts) (s []string) {
	for _, m := range list.Totals {
		s = append(s, m.String()+" "+m.Currency)
	}
	return s
}

func Cash(currency, opening string) ledger.AccountInput {
	m, err := money.Parse(opening, currency)
	if err != nil {
		panic(err)
	}
	return ledger.AccountInput{Name: "Wallet", Type: "cash", Currency: currency, OpeningBalance: m, OpeningDate: "2026-01-01"}
}
