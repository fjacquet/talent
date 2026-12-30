package accounts_test

import (
	"testing"

	"github.com/fjacquet/talent/internal/ledger/accounts"
)

// Without who knows the positions there is no service: a list or a closing would skip them.
func TestAccountsNeedPositions(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New took no Positions")
		}
	}()
	accounts.New(nil, nil)
}
