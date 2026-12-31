package httpapi

import "testing"

// The colour belongs to the person: kept with the profile, seen on every device, and by nobody else.
func TestColorOfAPerson(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	ben := w.client()
	ben.accept(map[string]string{"token": ann.invite(space), "name": "Ben"})
	color := func(c *client) any { return c.want(c.do("GET", "/me", nil), 200)["color"] }
	if got := color(ann); got != "green" {
		t.Fatalf("to begin with: %v", got)
	}
	for _, chosen := range []string{"blue", "plum", "terracotta", "slate", "green", "plum"} {
		ann.want(ann.do("PATCH", "/me", map[string]string{"color": chosen}), 204)
		if got := color(ann); got != chosen {
			t.Fatalf("after %s: %v", chosen, got)
		}
	}
	ann.problem(ann.do("PATCH", "/me", map[string]string{"color": "pink"}), 400, "invalid_request")
	ann.problem(ann.do("PATCH", "/me", map[string]string{}), 400, "invalid_request")
	// The one currency of her situation, or each by itself.
	currency := func(c *client) any { return c.want(c.do("GET", "/me", nil), 200)["situation_currency"] }
	if got := currency(ann); got != nil {
		t.Fatalf("to begin with: %v", got)
	}
	ann.want(ann.do("PATCH", "/me", map[string]string{"situation_currency": "CHF"}), 204)
	if a, b := currency(ann), currency(ben); a != "CHF" || b != nil || color(ann) != "plum" {
		t.Fatalf("Ann %v, Ben %v", a, b)
	}
	ann.problem(ann.do("PATCH", "/me", map[string]string{"situation_currency": "XYZ"}), 400, "invalid_request")
	ann.problem(ann.do("PATCH", "/me", map[string]string{"situation_currency": "EUR", "color": "blue"}), 400, "invalid_request")
	ann.want(ann.do("PATCH", "/me", map[string]string{"situation_currency": ""}), 204)
	if got := currency(ann); got != nil {
		t.Fatalf("each by itself again: %v", got)
	}
	// A second device of hers, and the other member.
	clear(ann.cookies)
	ann.want(ann.login(), 204)
	if a, b := color(ann), color(ben); a != "plum" || b != "green" {
		t.Fatalf("Ann %v, Ben %v", a, b)
	}
}
