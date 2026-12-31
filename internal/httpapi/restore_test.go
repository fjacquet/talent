package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// restorable is a stage whose export can be read back: its logos are pictures.
func restorable(t *testing.T) *stage {
	t.Helper()
	s := newStage(t, false)
	s.superExec(t, "UPDATE talent.logo SET image = decode($1, 'base64')", picture())
	return s
}

func (s *stage) superExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := s.db.Super.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (w *world) superExec(sql string) {
	w.t.Helper()
	if _, err := w.db.Super.Exec(context.Background(), sql); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) restore(export []byte) (string, error) {
	return ledger.ImportExport(context.Background(), w.svc, w.ledger, bytes.NewReader(export), int64(len(export)))
}

// rezip is export with its files changed by change.
func rezip(t *testing.T, export []byte, change func(files map[string]string)) []byte {
	t.Helper()
	files := unzip(t, export)
	change(files)
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, text := range files {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A stop between the books and the end of the restore: the same file finishes it.
func TestRestoreFinishes(t *testing.T) {
	s := restorable(t)
	export := s.export(t, holder, "fr")
	other := newWorld(t)
	other.superExec(`CREATE FUNCTION talent.stop() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN IF NOT NEW.restoring THEN RAISE EXCEPTION 'stopped'; END IF; RETURN NEW; END $$`)
	other.superExec("CREATE TRIGGER stop BEFORE UPDATE ON talent.space FOR EACH ROW EXECUTE FUNCTION talent.stop()")
	if _, err := other.restore(export); err == nil {
		t.Fatal("stopped restore succeeded")
	}
	other.superExec("DROP TRIGGER stop ON talent.space")
	// Another export of the same person is not mixed with the books already written.
	changed := rezip(t, export, func(files map[string]string) { files["LISEZMOI.txt"] += "." })
	if _, err := other.restore(changed); err == nil || !strings.Contains(err.Error(), "another export") {
		t.Fatalf("another export: %v", err)
	}
	operations := other.count("SELECT count(*) FROM talent.operation")
	if _, err := other.restore(export); err != nil {
		t.Fatal(err)
	}
	if n := other.count("SELECT count(*) FROM talent.operation"); n != operations || n == 0 {
		t.Errorf("%d operations, then %d", operations, n)
	}
	if n := other.count(`SELECT count(*) FROM talent.space s WHERE NOT restoring
		AND last_seq = (SELECT max(seq) FROM talent.change_log c WHERE c.space_id = s.id) AND last_seq > 0`); n != 1 {
		t.Error("the space is not closed to restoring with the numbers of its history")
	}
}

// The link alone failing: the error says how to get one.
func TestRestoreNamesTheWayToALink(t *testing.T) {
	s := restorable(t)
	zipped := s.export(t, holder, "fr")
	other := newWorld(t)
	other.superExec("REVOKE INSERT ON talent.invitation FROM talent_auth")
	var d export.Document
	if err := json.Unmarshal([]byte(unzip(t, zipped)["talent.json"]), &d); err != nil {
		t.Fatal(err)
	}
	if _, err := other.restore(zipped); err == nil || !strings.Contains(err.Error(), "invite-recovery "+d.ExportedBy.String()) {
		t.Fatalf("error = %v", err)
	}
}

// A second try must be of the same people; a family left empty can be dropped.
func TestRestoreSecondTry(t *testing.T) {
	s := restorable(t)
	first, second := s.export(t, holder, "fr"), s.export(t, reader, "fr")
	other := newWorld(t)
	other.superExec("REVOKE INSERT ON talent.split FROM talent_app")
	if _, err := other.restore(first); err == nil {
		t.Fatal("a restore that could not write succeeded")
	}
	other.superExec("GRANT INSERT ON talent.split TO talent_app")
	// The reader's export names them as the one administrator-to-be, with another role.
	if _, err := other.restore(second); err == nil || !strings.Contains(err.Error(), "other people") {
		t.Fatalf("other people: %v", err)
	}
	drop := func(zipped []byte) error {
		return export.DropRestore(context.Background(), other.svc, bytes.NewReader(zipped), int64(len(zipped)))
	}
	if err := drop(first); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"space", "membership", "app_user"} {
		if n := other.count("SELECT count(*) FROM talent." + table); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if _, err := other.restore(second); err != nil {
		t.Fatal(err)
	}
	// A family that is made is not one to drop.
	if err := drop(second); err == nil {
		t.Error("a restored family was dropped")
	}
	if n := other.count("SELECT count(*) FROM talent.space"); n != 1 {
		t.Errorf("%d spaces", n)
	}
}

// The imports of a restored family keep their number: "Défaire" sees them as imports, and stops at once.
func TestRestoredImportsAreImports(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	sent := c.want(c.do("POST", s.fill("/spaces/{space}/imports", holder),
		`{"name":"linked.xml","data":"`+base64Of(camtFile(s.secrets[1].iban, "2026-02-01", "-42.57", "Some shop"))+`"}`), http.StatusOK)
	c.want(c.do("POST", s.fill("/spaces/{space}/imports/preview/commit", holder), `{"digest":"`+sent["digest"].(string)+`"}`), http.StatusOK)
	other := newWorld(t)
	link, err := other.restore(s.export(t, holder, "fr"))
	if err != nil {
		t.Fatal(err)
	}
	again := other.register(link)
	next := again.want(again.do("GET", "/spaces/"+again.spaces()[0]+"/undo", ""), http.StatusOK)
	if next["import"] == nil || next["possible"] != false {
		t.Errorf("next undo = %v, want the import, refused", next)
	}
	const sources = "SELECT string_agg(source, ',' ORDER BY id) FROM talent.bank_line"
	var was, is string
	if err := s.db.Super.QueryRow(context.Background(), sources).Scan(&was); err != nil {
		t.Fatal(err)
	}
	if err := other.db.Super.QueryRow(context.Background(), sources).Scan(&is); err != nil {
		t.Fatal(err)
	}
	if was != is || !strings.Contains(was, "camt") {
		t.Errorf("sources = %q, want %q", is, was)
	}
}

func (w *world) register(link string) *client {
	w.t.Helper()
	c := w.client()
	options := c.do("POST", "/invitations/accept/begin", map[string]any{"token": tokenOf(link)})
	c.want(c.finish(c.attest(options)), http.StatusCreated)
	return c
}

// header is a PNG of that size, of which only the header is there.
func header(width, height uint32) string {
	data := binary.BigEndian.AppendUint32(nil, width)
	data = binary.BigEndian.AppendUint32(data, height)
	chunk := append([]byte("IHDR"), append(data, 8, 6, 0, 0, 0)...)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	return string(binary.BigEndian.AppendUint32(append(out, chunk...), crc32.ChecksumIEEE(chunk)))
}

func TestReadExportBounds(t *testing.T) {
	zipped := restorable(t).export(t, holder, "fr")
	read := func(data []byte) error {
		_, err := export.ReadExport(bytes.NewReader(data), int64(len(data)))
		return err
	}
	if err := read(zipped); err != nil {
		t.Fatal(err)
	}
	huge := rezip(t, zipped, func(files map[string]string) {
		for name := range files {
			if strings.HasPrefix(name, "logos/") {
				files[name] = header(60_000, 60_000)
			}
		}
	})
	if err := read(huge); err == nil {
		t.Error("a picture of 60 000 pixels a side is read")
	}
	counted := func(n int) []byte {
		return rezip(t, zipped, func(files map[string]string) {
			var d map[string]any
			if err := json.Unmarshal([]byte(files["talent.json"]), &d); err != nil {
				t.Fatal(err)
			}
			d["imports"].([]any)[0].(map[string]any)["rows"] = map[string]any{"new": n}
			b, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			files["talent.json"] = string(b)
		})
	}
	if err := read(counted(1_000_000_000_000)); err == nil {
		t.Error("an import of a million million rows is read")
	}
	// The lines above the titles of a full file come on top of its rows.
	if err := read(counted(5_001)); err != nil {
		t.Errorf("an import of a full file and one line above it: %v", err)
	}
}

// A validated statement comes back validated, its operations locked; merchant sites and those who
// left come back too.
func TestRestoreStatementsAndSites(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	open := func(account, to, closing string) string {
		return c.want(c.do("POST", s.fill("/spaces/{space}/accounts/"+account+"/statements", holder),
			`{"to_on":"`+to+`","closing":{"amount":"`+closing+`","currency":"CHF"}}`), http.StatusCreated)["id"].(string)
	}
	// The private account: 71000.13 - 41.57. The stage has drafts and validated statements already.
	// Begun before it was an account of securities.
	s.superExec(t, "UPDATE talent.account SET type = 'current' WHERE id = $1", s.values["private"])
	done := open(s.values["private"], "2026-02-28", "70958.56")
	s.superExec(t, "UPDATE talent.account SET type = 'invest' WHERE id = $1", s.values["private"])
	c.want(c.do("PUT", s.fill("/spaces/{space}/statements/"+done+"/ticks", holder),
		s.fill(`{"operation_ids":["{privateOp}"],"ticked":true}`, holder)), http.StatusOK)
	c.want(c.do("POST", s.fill("/spaces/{space}/statements/"+done+"/close", holder), ""), http.StatusOK)
	c.want(c.do("PUT", s.fill("/spaces/{space}/statements/{jointDraft}/ticks", holder),
		s.fill(`{"operation_ids":["{jointOp}"],"ticked":false}`, holder)), http.StatusOK)
	s.superExec(t, `INSERT INTO talent.known_site (space_id, label, site, image)
		SELECT id, 'some shop', 'example.org', decode($1, 'base64') FROM talent.space WHERE name = 'Hidden-space'`, picture())
	s.superExec(t, `INSERT INTO talent.known_site (space_id, label) SELECT id, 'refused' FROM talent.space WHERE name = 'Hidden-space'`)
	s.superExec(t, "UPDATE talent.category SET shops = true WHERE id = $1", s.values["food"])
	s.superExec(t, "UPDATE talent.payee SET site_refused = true WHERE id = $1", s.values["sharedPayee"])

	export := s.export(t, holder, "fr")
	other := newWorld(t)
	link, err := other.restore(export)
	if err != nil {
		t.Fatal(err)
	}
	again := other.register(link)
	space := "/spaces/" + again.spaces()[0]
	res := again.do("POST", space+"/export", "")
	if res.Code != http.StatusOK {
		t.Fatalf("export: %d %s", res.Code, res.Body)
	}
	a, b := unzip(t, export), unzip(t, res.Body.Bytes())
	one, two := comparable(t, a["talent.json"]), comparable(t, b["talent.json"])
	for key := range one {
		if !reflect.DeepEqual(one[key], two[key]) {
			x, _ := json.Marshal(one[key])
			y, _ := json.Marshal(two[key])
			t.Errorf("%s differs:\n%s\n%s", key, x, y)
		}
	}
	for _, want := range []string{`"state":"done"`, `"ticks"`, `"statement_id"`, `"site":"example.org"`, `"site_refused"`,
		`"shops":true`, `"name":"Hidden-person-Gina"`, `"object":"membership"`} {
		if !strings.Contains(a["talent.json"], want) {
			t.Errorf("the export holds no %s", want)
		}
	}
	delete(a, "talent.json")
	delete(b, "talent.json")
	if !reflect.DeepEqual(a, b) || len(a) < 4 {
		t.Errorf("the other files differ")
	}
	shown := again.want(again.do("GET", space+"/statements/"+done, ""), http.StatusOK)
	if shown["state"] != "done" {
		t.Errorf("statement = %v", shown["state"])
	}
	id := s.values["privateOp"]
	version := again.want(again.do("GET", space+"/operations/"+id, ""), http.StatusOK)["version"]
	body, err := json.Marshal(map[string]any{"version": version, "amount": map[string]string{"amount": "-1.00", "currency": "CHF"}})
	if err != nil {
		t.Fatal(err)
	}
	again.problem(again.do("PATCH", space+"/operations/"+id, string(body)), http.StatusConflict, "operation_locked")
}

// Merged names still lead to their target, lines linked and split by hand come back, and a merge done
// before cannot be taken back without holding up what is older.
func TestRestoreMergesAndLinks(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	post := func(path, body string, status int) map[string]any {
		return c.want(c.do("POST", s.fill("/spaces/{space}"+path, holder), s.fill(body, holder)), status)
	}
	spend := func(c *client, space, payee, category string) map[string]any {
		id := uuid.NewV7().String()
		return c.want(c.do("POST", space+"/operations", s.fill(`{"id":"`+id+`","account_id":"{joint}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-03-10","payee":"`+
			payee+`","splits":[{"category_id":`+category+`,"amount":{"amount":"-1.00","currency":"CHF"}}]}`, holder)), http.StatusCreated)
	}
	space := s.fill("/spaces/{space}", holder)
	post("/bank-lines/{line}/link", `{"operations":[{"id":"{jointOp}","version":1,"amount":{"amount":"-4.00","currency":"CHF"}}]}`, http.StatusOK)
	post("/operations/{linkedOp}/split", `{"version":1,"line_ids":["{splitLine}"]}`, http.StatusOK)
	temp := post("/categories", `{"name":"Passing","sense":"expense"}`, http.StatusCreated)["id"].(string)
	old := spend(c, space, "Old shop", `"`+temp+`"`)
	target := spend(c, space, "New shop", "null")
	// The last action that is no merge: the one to be offered after the restore.
	last := spend(c, space, "New shop", "null")
	c.want(c.do("POST", space+"/categories/"+temp+"/merge", s.fill(`{"into":"{fees}"}`, holder)), http.StatusNoContent)
	c.want(c.do("POST", space+"/payees/"+old["payee_id"].(string)+"/merge", `{"into":"`+target["payee_id"].(string)+`"}`), http.StatusNoContent)

	s.superExec(t, `INSERT INTO talent.label_once (space_id, sense, label, category_id)
		SELECT space_id, 'expense', 'new shop', id FROM talent.category WHERE id = $1`, s.fill("{food}", holder))

	export := s.export(t, holder, "fr")
	other := newWorld(t)
	link, err := other.restore(export)
	if err != nil {
		t.Fatal(err)
	}
	again := other.register(link)
	there := "/spaces/" + again.spaces()[0]
	res := again.do("POST", there+"/export", "")
	if res.Code != http.StatusOK {
		t.Fatalf("export: %d %s", res.Code, res.Body)
	}
	a, b := unzip(t, export), unzip(t, res.Body.Bytes())
	one, two := comparable(t, a["talent.json"]), comparable(t, b["talent.json"])
	for key := range one {
		if !reflect.DeepEqual(one[key], two[key]) {
			x, _ := json.Marshal(one[key])
			y, _ := json.Marshal(two[key])
			t.Errorf("%s differs:\n%s\n%s", key, x, y)
		}
	}
	for _, want := range []string{`"merged_into"`, `"method":"manual"`, `"object":"allocation"`, `"action":"split"`, `"action":"merge"`, `"label_once"`} {
		if !strings.Contains(a["talent.json"], want) {
			t.Errorf("the export holds no %s", want)
		}
	}
	// What the merges need to be taken back stays on the server.
	for _, secret := range []string{`"aliases"`, `"raised"`, `"common"`} {
		if strings.Contains(a["talent.json"], secret) {
			t.Errorf("the export holds %s", secret)
		}
	}
	next := again.want(again.do("GET", there+"/undo", ""), http.StatusOK)
	if next["possible"] != true || next["merge"] != nil {
		t.Fatalf("next undo = %v, want the operation before the merges", next)
	}
	undone := again.want(again.do("POST", there+"/undo", `{"action_ref":"`+next["action_ref"].(string)+`"}`), http.StatusOK)
	if len(undone["operations"].([]any)) != 0 {
		t.Errorf("undone = %v", undone)
	}
	if got := again.do("GET", there+"/operations/"+last["id"].(string), ""); got.Code != http.StatusGone {
		t.Errorf("the undone operation: %d", got.Code)
	}
	// The old name still leads to the target.
	if got := spend(again, there, "old SHOP", "null"); got["payee_id"] != target["payee_id"] || got["payee"] != "New shop" {
		t.Errorf("the old name gives %v %v", got["payee"], got["payee_id"])
	}
}

// Whoever exported, what they saw comes back with the same balances.
func TestRestoreOfEveryPerson(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	c.want(c.do("PUT", s.fill("/spaces/{space}/known-labels", holder),
		s.fill(`{"kind":"name","sense":"expense","label":"some shop","category_id":"{food}"}`, holder)), http.StatusNoContent)
	balances := func(t *testing.T, export []byte) map[string]any {
		t.Helper()
		var d struct {
			Accounts []struct {
				ID       string
				Balance  any
				Closed   bool
				ClosedAt any `json:"closed_at"`
				Level    string
			}
			Known []any `json:"known_labels"`
		}
		if err := json.Unmarshal([]byte(unzip(t, export)["talent.json"]), &d); err != nil {
			t.Fatal(err)
		}
		// David's own family knows no label.
		if person := t.Name(); len(d.Known) == 0 && !strings.HasSuffix(person, "own_space") {
			t.Error("no known label in the export")
		}
		out := map[string]any{}
		for _, a := range d.Accounts {
			out[a.ID] = []any{a.Balance, a.Closed}
			// The API says yes or no to who has the balance alone, and so does the export.
			if a.Level == "balance" && a.ClosedAt != nil {
				t.Errorf("the balance level is told when an account was closed: %v", a.ClosedAt)
			}
		}
		return out
	}
	for _, person := range []int{editor, reader, balance, none, ownSpace} {
		t.Run(personNames[person], func(t *testing.T) {
			export := s.export(t, person, "fr")
			other := newWorld(t)
			link, err := other.restore(export)
			if err != nil {
				t.Fatal(err)
			}
			again := other.register(link)
			res := again.do("POST", "/spaces/"+again.spaces()[0]+"/export", "")
			if res.Code != http.StatusOK {
				t.Fatalf("export: %d %s", res.Code, res.Body)
			}
			if was, is := balances(t, export), balances(t, res.Body.Bytes()); !reflect.DeepEqual(was, is) {
				t.Errorf("accounts = %v, want %v", is, was)
			}
		})
	}
}

// Budgets come back with their lines and amounts, that of another member with them, shared as it was.
func TestRestoreBudgets(t *testing.T) {
	s := restorable(t)
	ctx := context.Background()
	var alice, bruno store.Who
	for who, id := range map[*store.Who]int{&alice: holder, &bruno: editor} {
		if err := s.db.Super.QueryRow(ctx, "SELECT space_id, id FROM talent.app_user, talent.account_access WHERE user_id = id AND account_id = $1 AND name LIKE $2",
			s.values["joint"], "%"+[]string{"Alice", "Bruno"}[id]).Scan(&who.Space, &who.User); err != nil {
			t.Fatal(err)
		}
	}
	amount, err := money.Parse("10.00", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.ledger.Budgets.CreateBudget(ctx, bruno, budgets.BudgetInput{Name: "His", Currency: "CHF",
		Accounts: []uuid.UUID{uuid.MustParse(s.values["joint"])},
		Lines:    []budgets.LineInput{{Side: "spent", Amount: amount, Every: 2, Unit: "week", Starts: "2026-01-05", Carry: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Budgets.ShareBudget(ctx, bruno, id, []uuid.UUID{alice.User}); err != nil {
		t.Fatal(err)
	}
	export := s.export(t, holder, "fr")
	other := newWorld(t)
	if _, err := other.restore(export); err != nil {
		t.Fatal(err)
	}
	// The saved report of the stage, with its two accounts; a relative period stays one.
	for sql, want := range map[string]int{
		"SELECT count(*) FROM talent.saved_report WHERE name = 'Hidden-report' AND back = 0 AND chosen": 1,
		"SELECT count(*) FROM talent.saved_report_account":                                              2,
		"SELECT count(*) FROM talent.budget":                                                            3, "SELECT count(*) FROM talent.budget_line": 3,
		"SELECT count(*) FROM talent.budget_amount": 3, "SELECT count(*) FROM talent.goal WHERE set_aside = 321.09": 1,
		"SELECT count(*) FROM talent.budget_share":                                                           3,
		"SELECT count(*) FROM talent.budget WHERE name = 'His' AND owner_id = '" + bruno.User.String() + "'": 1,
	} {
		if n := other.count(sql); n != want {
			t.Errorf("%s = %d, want %d", sql, n, want)
		}
	}
}

// The positions come back as they were: holdings, movements with their money, and prices.
func TestRestorePositions(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	c.want(c.do("POST", s.fill("/spaces/{space}/trades", holder), s.fill(`{"id":"{newTrade}","holding_id":"{jointHolding}",
		"day":"2026-02-02","kind":"buy","quantity":"0.00012345","amount":{"amount":"2.00","currency":"CHF"}}`, holder)), http.StatusCreated)
	var alice store.Who
	if err := s.db.Super.QueryRow(context.Background(), "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	s.quoted(alice, uuid.MustParse(s.values["jointHolding"]), "HID2.SW", "2026-02-03")
	positions := func(export []byte) string {
		var d map[string]json.RawMessage
		if err := json.Unmarshal([]byte(unzip(t, export)["talent.json"]), &d); err != nil {
			t.Fatal(err)
		}
		if len(d["holdings"]) == 0 || len(d["trades"]) == 0 || len(d["prices"]) == 0 || len(d["quotes"]) == 0 || len(d["quote_splits"]) == 0 {
			t.Fatal("no positions in the export")
		}
		return string(d["holdings"]) + string(d["trades"]) + string(d["prices"]) + string(d["quotes"]) + string(d["quote_splits"])
	}
	export := s.export(t, holder, "fr")
	other := newWorld(t)
	link, err := other.restore(export)
	if err != nil {
		t.Fatal(err)
	}
	again := other.register(link)
	res := again.do("POST", "/spaces/"+again.spaces()[0]+"/export", "")
	if res.Code != http.StatusOK {
		t.Fatalf("export: %d %s", res.Code, res.Body)
	}
	if was, is := positions(export), positions(res.Body.Bytes()); was != is {
		t.Errorf("positions = %s, want %s", is, was)
	}
}
