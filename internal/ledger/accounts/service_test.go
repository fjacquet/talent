package accounts_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/store"
)

// Without who knows the positions, neither a list nor a closing: no database is needed to be refused.
func TestAccountsNeedPositions(t *testing.T) {
	s := accounts.New(nil)
	if list, err := s.ListAccounts(ctx, store.Who{}); err == nil || list.Accounts != nil {
		t.Errorf("list: %+v, %v", list, err)
	}
	if list, err := s.AccountsTx(ctx, nil, uuid.Nil()); err == nil || list != nil {
		t.Errorf("list in a transaction: %+v, %v", list, err)
	}
	if err := s.CloseAccount(ctx, store.Who{}, uuid.NewV7()); err == nil {
		t.Error("an account was closed")
	}
}
