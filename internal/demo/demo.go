// Package demo fills a server with a fictitious family, to show Talent without anybody's data.
package demo

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// months is how far back the books go, this month included.
const months = 6

// books writes as the application does, and keeps the first error.
type books struct {
	ctx        context.Context
	ledger     *ledger.Service
	today      time.Time
	categories map[string]uuid.UUID
	err        error
}

// Reset erases what visitors did and writes the family again, up to today.
func Reset(ctx context.Context, signer *auth.Service, book *ledger.Service, now time.Time) error {
	if err := signer.ExpireDemo(ctx); err != nil {
		return err
	}
	return Fill(ctx, signer, book, now)
}

// Fill writes the demonstration family, unless it already has an account.
func Fill(ctx context.Context, signer *auth.Service, book *ledger.Service, now time.Time) error {
	family, err := signer.AddDemoFamily(ctx)
	if err != nil {
		return err
	}
	for _, who := range family {
		have, err := book.Accounts.ListAccounts(ctx, who)
		if err != nil {
			return err
		}
		if len(have.Accounts) > 0 {
			return nil
		}
	}
	alix, sacha := family[0], family[1]
	if err := book.Names.SeedCategories(ctx, alix, "fr"); err != nil {
		return err
	}
	list, err := book.Names.Categories(ctx, alix)
	if err != nil {
		return err
	}
	b := &books{ctx: ctx, ledger: book, categories: map[string]uuid.UUID{},
		today: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)}
	for _, c := range list {
		b.categories[c.Name] = c.ID
	}
	b.write(alix, sacha)
	return b.err
}

func (b *books) write(alix, sacha store.Who) {
	joint := b.account(alix, "Compte commun", "current", "4200 CHF")
	card := b.account(alix, "Carte de crédit", "card", "0 CHF")
	savings := b.account(alix, "Épargne vacances", "savings", "6000 CHF")
	euros := b.account(alix, "Compte euros", "current", "350 EUR")
	// Alix never learns that these exist.
	own := b.account(sacha, "Compte de Sacha", "current", "1500 CHF")
	cash := b.account(sacha, "Porte-monnaie", "cash", "80 CHF")
	b.share(alix, joint, sacha, terms.LevelEdit)
	b.share(alix, savings, sacha, terms.LevelBalance)

	for m := months - 1; m >= 0; m-- {
		b.spend(alix, joint, m, 3, "Assurance Exemple", "Assurance Maladie", "-412.35 CHF")
		b.spend(alix, joint, m, 5, "Swisscom", "Abonnements", "-79.90 CHF")
		b.spend(sacha, own, m, 25, "Librairie du Pont", "Salaire", "3100 CHF")
		b.move(alix, joint, savings, m, 26, "1500 CHF", "1500 CHF")
		b.move(sacha, own, joint, m, 26, "1200 CHF", "1200 CHF")
		b.move(sacha, own, cash, m, 2, "100 CHF", "100 CHF")
		for week := range 4 {
			// The same amounts at each start, but not the same every week.
			vary := (m*7 + week*3) % 10
			b.spend(alix, joint, m, 4+week*7, []string{"Migros", "Coop"}[week%2], "Courses", fmt.Sprintf("-%d.%d5 CHF", 88+vary*4, vary))
			b.spend(alix, card, m, 6+week*7, "Brasserie des Halles", "Restaurants", fmt.Sprintf("-%d.50 CHF", 42+vary*3))
			b.spend(sacha, cash, m, 5+week*7, "Boulangerie du Pont", "Alimentation", fmt.Sprintf("-%d.80 CHF", 9+vary))
		}
		b.spend(alix, joint, m, 9, "CFF", "Transports Publics", fmt.Sprintf("-%d.00 CHF", 64+m*6))
		b.spend(alix, card, m, 17, "Digitec", "Shopping", fmt.Sprintf("-%d.00 CHF", 49+m*23))
		b.spend(sacha, own, m, 14, "Escalade du Nord", "Sport", "-85 CHF")
		b.move(alix, joint, card, m, 28, "350 CHF", "350 CHF")
	}

	// The rent and a salary come back by themselves: written from the oldest month, then ahead.
	b.repeat(alix, joint, 1, "Régie du Lac", "Logement", "-1850 CHF")
	b.repeat(alix, joint, 25, "Atelier Nord", "Salaire", "5200 CHF")
	b.securities(alix)
	b.loan(alix, joint)

	b.move(alix, joint, euros, 2, 10, "480 CHF", "500 EUR")
	b.spend(alix, euros, 2, 16, "Hôtel de la Plage", "Vacances", "-312.00 EUR")
	b.spend(alix, euros, 2, 18, "Trattoria del Porto", "Restaurants", "-64.50 EUR")
	b.enter(alix, entries.OperationInput{Account: joint, Payee: "Galaxus", Note: "Bureau et lampe", Amount: b.money("-268.90 CHF"),
		Splits: []entries.SplitInput{b.line("Mobilier", "-219.00 CHF"), b.line("Équipement Maison", "-49.90 CHF")}}, b.day(1, 12))
	b.enter(alix, entries.OperationInput{Account: joint, Payee: "Galaxus", Note: "Lampe rendue", Amount: b.money("49.90 CHF"),
		Splits: []entries.SplitInput{{Category: b.category("Équipement Maison"), Amount: b.money("49.90 CHF"), Refund: true}}}, b.day(1, 20))
	// One left to file, and one planned.
	b.enter(alix, entries.OperationInput{Account: joint, Payee: "Marché du Pont", Amount: b.money("-23.40 CHF")}, b.today)
	b.enter(alix, entries.OperationInput{Account: joint, Payee: "Garage du Lac", Note: "Service annuel", Amount: b.money("-640 CHF"),
		Splits: []entries.SplitInput{b.line("Voiture", "-640 CHF")}}, b.today.AddDate(0, 0, 10))
	b.budget(alix, joint, sacha)
	b.goal(alix, savings)
}

// loan is a car bought on credit, paid from the shared account, its instalments recorded up to today.
func (b *books) loan(who store.Who, from uuid.UUID) {
	owed := b.account(who, "Crédit voiture", "loan", "-18000 CHF")
	if b.err != nil {
		return
	}
	first := terms.Date(b.day(months-1, 20).Format(time.DateOnly))
	b.keep(b.ledger.Loans.SetLoan(b.ctx, who, owed, loans.LoanInput{Kind: "fixed", Every: 1, FirstOn: first, Count: 48,
		Insurance: b.money("0 CHF"), Rates: []loans.LoanRate{{From: first, Rate: "3.9"}},
		InterestCategory: b.category("Frais Bancaires"), Paying: entries.Set(&from)}))
	for range months {
		if b.err != nil {
			return
		}
		view, err := b.ledger.Loans.Loan(b.ctx, who, owed)
		b.keep(err)
		if b.err != nil || len(view.Rows) == 0 || view.Rows[0].Day > b.today.Format(time.DateOnly) {
			return
		}
		r := view.Rows[0]
		_, err = b.ledger.Loans.RecordInstalment(b.ctx, who, owed, loans.InstalmentInput{Day: terms.Date(r.Day), Date: terms.Date(r.Day),
			Paid: r.Payment, Interest: r.Interest, Insurance: r.Insurance, ExpenseID: uuid.NewV7(), ID: uuid.NewV7(),
			OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from})
		b.keep(err)
	}
}

// budget is the one of the household, on the shared account, which both read.
func (b *books) budget(who store.Who, account uuid.UUID, with store.Who) {
	start := terms.Date(b.day(months-1, 1).Format(time.DateOnly))
	in := budgets.BudgetInput{Name: "Ménage", Currency: "CHF", Accounts: []uuid.UUID{account}}
	line := func(category, amount string) {
		id := b.category(category)
		if category != "" && id == nil {
			return // TALENT_CATEGORIES_FILE may name others.
		}
		in.Lines = append(in.Lines, budgets.LineInput{Category: id, Side: "spent", Amount: b.money(amount), Every: 1, Unit: "month", Starts: start})
	}
	line("Courses", "450 CHF")
	line("Logement", "1900 CHF")
	line("Transports Publics", "80 CHF")
	line("", "800 CHF")
	if b.err != nil {
		return
	}
	id, err := b.ledger.Budgets.CreateBudget(b.ctx, who, in)
	b.keep(err)
	if b.err == nil {
		b.keep(b.ledger.Budgets.ShareBudget(b.ctx, who, id, []uuid.UUID{with.User}))
	}
}

func (b *books) goal(who store.Who, account uuid.UUID) {
	due := terms.Date(b.today.AddDate(0, 8, 0).Format(time.DateOnly))
	// Two share the account: each has its own part. The second comes back every year.
	aside, part, every := b.money("8000 CHF"), b.money("1500 CHF"), 12
	tax := terms.Date(b.today.AddDate(0, 5, 0).Format(time.DateOnly))
	for _, in := range []budgets.GoalInput{
		{Name: "Vacances d’été", Account: account, Target: b.money("20000 CHF"), Due: &due, SetAside: entries.Set(&aside)},
		{Name: "Impôts", Account: account, Target: b.money("4800 CHF"), Due: &tax, SetAside: entries.Set(&part), Every: entries.Set(&every)},
	} {
		if b.err == nil {
			_, err := b.ledger.Budgets.SetGoal(b.ctx, who, uuid.Nil(), in)
			b.keep(err)
		}
	}
}

// securities is an account of Alix alone, with invented holdings: a fund, a foreign share that pays a
// taxed dividend, and a token that gives rewards.
func (b *books) securities(alix store.Who) {
	account := b.account(alix, "Titres et crypto", "invest", "12000 CHF")
	fund := b.holding(alix, account, "Fonds Monde Exemple", "EXM", "security", "CHF")
	share := b.holding(alix, account, "Société Exemple", "SEXA", "security", "USD")
	token := b.holding(alix, account, "Jeton Exemple", "JEX", "crypto", "CHF")
	b.trade(alix, fund, "buy", 5, 4, "20", "2000 CHF", "9 CHF", "")
	b.trade(alix, fund, "buy", 3, 4, "15", "1605 CHF", "9 CHF", "")
	b.trade(alix, fund, "sell", 1, 8, "5", "560 CHF", "9 CHF", "")
	b.trade(alix, share, "buy", 4, 11, "12.5", "1500 USD", "", "1340 CHF")
	b.trade(alix, share, "dividend", 1, 15, "", "18 USD", "2.70 USD", "13.60 CHF")
	b.trade(alix, token, "buy", 2, 19, "0.04", "900 CHF", "4.50 CHF", "")
	b.trade(alix, token, "reward", 1, 19, "0.000125", "", "", "")
	for _, price := range []struct {
		holding uuid.UUID
		price   string
	}{{fund, "112.40"}, {share, "128.75"}, {token, "24150"}} {
		if b.err == nil {
			b.keep(b.ledger.Securities.SetPrice(b.ctx, alix, price.holding, terms.Date(b.today.Format(time.DateOnly)), price.price))
		}
	}
}

func (b *books) holding(who store.Who, account uuid.UUID, name, symbol, nature, currency string) uuid.UUID {
	if b.err != nil {
		return uuid.Nil()
	}
	h, err := b.ledger.Securities.CreateHolding(b.ctx, who, securities.Holding{ID: uuid.NewV7(), Account: account, Name: name, Symbol: symbol,
		Nature: nature, Currency: currency})
	b.keep(err)
	return h.ID
}

// trade enters one movement; "" leaves an amount out, and paid is what the account paid or received.
func (b *books) trade(who store.Who, holding uuid.UUID, kind string, back, day int, quantity, amount, fee, paid string) {
	on := b.day(back, day)
	if on.After(b.today) || b.err != nil {
		return
	}
	given := func(text string) *money.Money {
		if text == "" {
			return nil
		}
		m := b.money(text)
		return &m
	}
	_, err := b.ledger.Securities.CreateTrade(b.ctx, who, securities.TradeInput{ID: uuid.NewV7(), Holding: holding, Kind: kind,
		Day: terms.Date(on.Format(time.DateOnly)), Quantity: quantity, Amount: given(amount), Fee: given(fee), Money: given(paid)})
	b.keep(err)
}

// day is one day of the month that is back months ago.
func (b *books) day(back, day int) time.Time {
	return time.Date(b.today.Year(), b.today.Month()-time.Month(back), day, 0, 0, 0, 0, time.UTC)
}

// money reads an amount and its currency, such as "-12.50 CHF".
func (b *books) money(text string) money.Money {
	amount, currency, _ := strings.Cut(text, " ")
	m, err := money.Parse(amount, currency)
	b.keep(err)
	return m
}

func (b *books) category(name string) *uuid.UUID {
	id, ok := b.categories[name]
	if !ok {
		return nil // TALENT_CATEGORIES_FILE may name others.
	}
	return &id
}

func (b *books) line(category, amount string) entries.SplitInput {
	return entries.SplitInput{Category: b.category(category), Amount: b.money(amount)}
}

func (b *books) keep(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *books) account(who store.Who, name, kind, opening string) uuid.UUID {
	balance := b.money(opening)
	in := accounts.AccountInput{Name: name, Type: kind, Currency: balance.Currency, OpeningBalance: balance,
		OpeningDate: b.day(months-1, 1).Format(time.DateOnly)}
	if b.err != nil {
		return uuid.Nil()
	}
	a, err := b.ledger.Accounts.CreateAccount(b.ctx, who, in)
	b.keep(err)
	return a.ID
}

func (b *books) share(who store.Who, account uuid.UUID, with store.Who, level int) {
	if b.err == nil {
		b.keep(b.ledger.Accounts.SetAccess(b.ctx, who, account, with.User, level))
	}
}

// spend enters an amount of one category, and nothing for a day still to come.
func (b *books) spend(who store.Who, account uuid.UUID, back, day int, payee, category, amount string) uuid.UUID {
	on := b.day(back, day)
	if on.After(b.today) || b.err != nil {
		return uuid.Nil()
	}
	m := b.money(amount)
	return b.enter(who, entries.OperationInput{Account: account, Payee: payee, Amount: m,
		Splits: []entries.SplitInput{{Category: b.category(category), Amount: m}}}, on)
}

// repeat enters what has happened of a monthly operation, as spend does, and makes a series of the last.
func (b *books) repeat(who store.Who, account uuid.UUID, day int, payee, category, amount string) {
	var last uuid.UUID
	for m := months - 1; m >= 0; m-- {
		if id := b.spend(who, account, m, day, payee, category, amount); id != uuid.Nil() {
			last = id
		}
	}
	if b.err != nil || last == uuid.Nil() {
		return
	}
	_, err := b.ledger.Plan.CreateSchedule(b.ctx, who, plan.ScheduleInput{ID: uuid.NewV7(), From: &last,
		Rule: plan.Rule{Every: 1, Unit: "month"}, Remind: 5})
	b.keep(err)
}

// enter writes one operation.
func (b *books) enter(who store.Who, in entries.OperationInput, on time.Time) uuid.UUID {
	if b.err != nil {
		return uuid.Nil()
	}
	date := terms.Date(on.Format(time.DateOnly))
	in.ID, in.OperatedOn = uuid.NewV7(), &date
	_, err := b.ledger.Entries.CreateOperation(b.ctx, who, in)
	b.keep(err)
	b.clear(who, in.ID, on)
	return in.ID
}

// clear marks as seen at the bank what is older than three weeks.
func (b *books) clear(who store.Who, operation uuid.UUID, on time.Time) {
	if b.err != nil || !on.Before(b.today.AddDate(0, 0, -21)) {
		return
	}
	_, err := b.ledger.Entries.Transition(b.ctx, who, operation, 1, "clear")
	b.keep(err)
}

func (b *books) move(who store.Who, from, to uuid.UUID, back, day int, sent, received string) {
	on := b.day(back, day)
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
		Sent: b.money(sent), Received: b.money(received), Date: terms.Date(on.Format(time.DateOnly))}
	if on.After(b.today) || b.err != nil {
		return
	}
	_, err := b.ledger.Entries.CreateTransfer(b.ctx, who, in)
	b.keep(err)
	b.clear(who, in.OutID, on)
	b.clear(who, in.InID, on)
}
