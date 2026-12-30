package export

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/logo"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Reading an export back into a new family. The space must be marked as being restored.

const (
	// maxDocument bounds talent.json, which is read whole.
	maxDocument = 1 << 30
	// maxImportRows is far above what one file gives: its rows, at most 10,000 for a history, and on
	// top of them the lines above the titles and the balances that could not be read.
	maxImportRows = 50_000
)

// Archive is an export that was opened and read.
type Archive struct {
	Document Document
	// Images are by their file in the ZIP.
	Images map[string][]byte
	// hash tells this export from any other.
	hash string
}

func unreadable(format string, args ...any) error {
	return fmt.Errorf("not a readable Talent export: "+format, args...)
}

// ReadExport reads a ZIP that Export wrote. A ZIP that was cut has no directory and is refused.
func ReadExport(r io.ReaderAt, size int64) (*Archive, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, unreadable("%w", err)
	}
	read := func(name string, max int64) ([]byte, error) {
		f, err := z.Open(name)
		if err != nil {
			return nil, unreadable("%w", err)
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, max+1))
		if err == nil && int64(len(b)) > max {
			err = errors.New(name + " is too large")
		}
		if err != nil {
			return nil, unreadable("%w", err)
		}
		return b, nil
	}
	data, err := read("talent.json", maxDocument)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	// The file as it came, not decompressed.
	// nosemgrep: go.lang.security.decompression_bomb.potential-dos-via-decompression-bomb
	if _, err := io.Copy(sum, io.NewSectionReader(r, 0, size)); err != nil {
		return nil, err
	}
	a := &Archive{Images: map[string][]byte{}, hash: hex.EncodeToString(sum.Sum(nil))}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a.Document); err != nil {
		return nil, unreadable("%w", err)
	}
	d := &a.Document
	if d.Format != ExportFormat || d.Version != ExportVersion {
		return nil, unreadable("format %q version %d", d.Format, d.Version)
	}
	for _, x := range d.Imports {
		total := 0
		for _, n := range x.Rows {
			if n < 0 || n > maxImportRows-total {
				return nil, unreadable("import %s has too many rows", x.ID)
			}
			total += n
		}
	}
	for _, x := range d.Loans {
		in := loans.LoanInput{Kind: x.Kind, Every: x.Every, FirstOn: x.FirstOn, Count: x.Count, Insurance: x.Insurance, Rates: x.Rates}
		if err := in.Check(x.Insurance.Currency); err != nil {
			return nil, unreadable("loan %s: %w", x.Account, err)
		}
	}
	var logos []*ExportLogo
	for _, x := range d.Accounts {
		logos = append(logos, x.Logo)
	}
	for _, x := range d.Payees {
		logos = append(logos, x.Logo)
	}
	var files []string
	for _, l := range logos {
		if l != nil {
			files = append(files, l.File)
		}
	}
	for _, k := range d.Sites {
		if k.File != "" {
			files = append(files, k.File)
		}
	}
	// Once each, however many name it.
	for _, file := range files {
		if a.Images[file] != nil {
			continue
		}
		picture, err := read(file, 1<<18)
		if err != nil {
			return nil, err
		}
		config, err := png.DecodeConfig(bytes.NewReader(picture))
		if err != nil {
			return nil, unreadable("%s: %w", file, err)
		}
		if max(config.Width, config.Height) > logo.MaxSide {
			return nil, unreadable("%s is too large a picture", file)
		}
		a.Images[file] = picture
	}
	return a, nil
}

// gone are the people that the export names and who are no longer members.
func (d *Document) gone() (list []uuid.UUID) {
	known := map[uuid.UUID]bool{uuid.Nil(): true}
	for _, m := range d.Members {
		known[m.ID] = true
	}
	add := func(id uuid.UUID) {
		if !known[id] {
			known[id] = true
			list = append(list, id)
		}
	}
	for _, c := range d.History {
		add(c.Author)
	}
	for _, o := range d.Operations {
		add(o.CreatedBy)
		if o.ClearedBy != nil {
			add(*o.ClearedBy)
		}
	}
	for _, l := range d.Links {
		add(l.Author)
	}
	for _, x := range d.Statements {
		add(x.Author)
		if x.AuthorDone != nil {
			add(*x.AuthorDone)
		}
	}
	for _, c := range d.History {
		if c.Object == "membership" {
			add(c.ID)
		}
	}
	for _, p := range d.Former {
		add(p.ID)
	}
	return list
}

// Restore writes the books of a into the empty space of who, the person of the export, who holds every
// account. All or nothing. It answers the number of the last action of the history.
//
// It checks no right and writes without next_seq (WriteUnnumbered): the caller has made the space with
// auth.BeginRestore, which marks it as being restored and makes its people without a key, so nobody can
// sign in to it. The actions are numbered 1 to last in the order of the file, and the caller then gives
// last to EndRestore. The database takes the authorship of others and the past times of the history only
// while the mark is there.
func (s *Service) Restore(ctx context.Context, who store.Who, a *Archive) (last int64, err error) {
	d := &a.Document
	err = base.Translate(s.db.WriteUnnumbered(ctx, who, func(tx pgx.Tx) error {
		// An operator waits for a whole family.
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
			return err
		}
		done, seq, err := restoredBefore(ctx, tx, a.hash)
		if err != nil || done {
			last = seq
			return err
		}
		r := &restoring{tx: tx, batch: &pgx.Batch{}, d: d, a: a, who: who}
		if err := r.categories(); err != nil {
			return err
		}
		// The number of each action of the history, in the order of the file.
		numbers := map[uuid.UUID]int64{}
		for _, c := range d.History {
			if numbers[c.Ref] == 0 {
				last++
				numbers[c.Ref] = last
			}
		}
		r.numbers = numbers
		r.sites()
		if err := r.accounts(); err != nil {
			return err
		}
		if err := r.holdings(); err != nil {
			return err
		}
		if err := r.payees(); err != nil {
			return err
		}
		if err := r.send(ctx); err != nil {
			return err
		}
		if err := r.operations(ctx); err != nil {
			return err
		}
		if err := r.trades(); err != nil {
			return err
		}
		r.marketData()
		r.imports()
		r.bankLines()
		r.statements()
		r.schedules()
		r.closeAccounts()
		if err := r.budgets(); err != nil {
			return err
		}
		if err := r.goals(); err != nil {
			return err
		}
		r.loans()
		r.claims()
		r.ignored()
		if err := r.reports(); err != nil {
			return err
		}
		if err := r.rules(); err != nil {
			return err
		}
		return r.history(ctx)
	}))
	return last, err
}

// restoredBefore says whether an earlier try wrote the books of the export with this mark, and then the
// number of the last action. Books of another export are an error.
func restoredBefore(ctx context.Context, tx pgx.Tx, hash string) (done bool, last int64, err error) {
	// An earlier try may have written the books and stopped before the end: what stands for the
	// lines of others' imports bears the mark of the export that did.
	var written string
	err = tx.QueryRow(ctx, "SELECT file_hash FROM import WHERE space_id = "+base.CurSpace+" AND author = "+base.CurUser+
		" AND format = 'restored' LIMIT 1").Scan(&written)
	switch {
	case err == nil && written == hash:
		err = tx.QueryRow(ctx, "SELECT coalesce(max(seq), 0) FROM change_log WHERE space_id = "+base.CurSpace).Scan(&last)
		return true, last, err
	case err == nil:
		return false, 0, errOtherExport
	case !errors.Is(err, pgx.ErrNoRows):
		return false, 0, err
	}
	// Books without that mark are those of an export of someone else.
	var books bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+")").Scan(&books); err != nil {
		return false, 0, err
	}
	if books {
		return false, 0, errOtherExport
	}
	return false, 0, nil
}

func jsonText(raw json.RawMessage) *string {
	if raw == nil {
		return nil
	}
	s := string(raw)
	return &s
}

var errOtherExport = errors.New("the books of another export of this family are already written here: " +
	"finish with that file")

// DropRestore removes the family that a failed try of the export in r left, while nothing is in its books.
// For the operator of the server: it checks no right.
func DropRestore(ctx context.Context, signer *auth.Service, r io.ReaderAt, size int64) error {
	a, err := ReadExport(r, size)
	if err != nil {
		return err
	}
	people := a.Document.gone()
	for _, m := range a.Document.Members {
		people = append(people, m.ID)
	}
	return signer.DropRestore(ctx, a.Document.Family.ID, people)
}

// ImportExport makes a new family from the export in r, and returns the link by which the person of
// the export, its administrator, gets their keys. The other members have a name and no key.
// For the operator of the server: it checks no right.
func ImportExport(ctx context.Context, signer *auth.Service, book *Service, r io.ReaderAt, size int64) (link string, err error) {
	a, err := ReadExport(r, size)
	if err != nil {
		return "", err
	}
	d := &a.Document
	who := store.Who{User: d.ExportedBy, Space: d.Family.ID}
	members, found := make([]auth.Person, len(d.Members)), false
	for i, m := range d.Members {
		members[i] = auth.Person{ID: m.ID, Name: m.Name, Role: m.Role}
		if m.ID == who.User {
			members[i].Role, found = "admin", true
		}
	}
	if !found {
		return "", unreadable("the person of the export is not a member")
	}
	names := map[uuid.UUID]string{}
	for _, p := range d.Former {
		names[p.ID] = p.Name
	}
	var former []auth.Person
	for _, id := range d.gone() {
		former = append(former, auth.Person{ID: id, Name: cmp.Or(names[id], "—")})
	}
	if err := signer.BeginRestore(ctx, who.Space, d.Family.Name, d.Family.Timezone, members, former); err != nil {
		return "", err
	}
	last, err := book.Restore(ctx, who, a)
	switch {
	case errors.Is(err, errOtherExport):
		return "", err
	case err != nil:
		return "", fmt.Errorf("the books were not written; nobody can sign in to what was made, and the command can be run again: %w", err)
	}
	return signer.EndRestore(ctx, who.Space, who.User, last)
}
