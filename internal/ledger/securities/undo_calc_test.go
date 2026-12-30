package securities

import "testing"

func TestShownTrade(t *testing.T) {
	before, after := []byte(`{"kind":"buy","quantity":"1"}`), []byte(`{"kind":"buy","quantity":"2"}`)
	swapped := []byte(`{"kind":"sell","quantity":"3","swap_id":"01890000-0000-7000-8000-000000000000"}`)
	for _, c := range []struct {
		before, after  []byte
		kind, quantity string
	}{{before, after, "buy", "2"}, {before, nil, "buy", "1"}, {nil, swapped, "swap", "3"}} {
		_, got, err := shownTrade(c.before, c.after)
		if err != nil || got.Kind != c.kind || got.Quantity != c.quantity {
			t.Errorf("%+v %v, want %s %s", got, err, c.kind, c.quantity)
		}
	}
}
