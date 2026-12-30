package ledgertest

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) AccountList(who store.Who) accounts.Accounts {
	b.T.Helper()
	list, err := b.Accounts.ListAccounts(ctx, who)
	b.Must(err)
	return list
}

func Find(t *testing.T, list accounts.Accounts, id uuid.UUID) accounts.Account {
	t.Helper()
	for _, a := range list.Accounts {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("account %s is not listed", id)
	return accounts.Account{}
}

func Totals(list accounts.Accounts) (s []string) {
	for _, m := range list.Totals {
		s = append(s, m.String()+" "+m.Currency)
	}
	return s
}

func Cash(currency, opening string) accounts.AccountInput {
	m, err := money.Parse(opening, currency)
	if err != nil {
		panic(err)
	}
	return accounts.AccountInput{Name: "Wallet", Type: "cash", Currency: currency, OpeningBalance: m, OpeningDate: "2026-01-01"}
}
