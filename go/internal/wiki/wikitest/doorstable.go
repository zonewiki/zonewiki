// The table of what the doors answer who may not see a place
// (DoorsTable), read by the doors' tests of web and mcp, each from its
// own testdata.

package wikitest

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// DoorsAsk: one ask of the doors' probe: the door (a route, a tool and
// its arguments), who asks and the place asked of (DoorsAims' name).
type DoorsAsk struct {
	Door, Asker, Place string
}

// DoorsTable: the answer written down for each ask of the doors' probe.
type DoorsTable map[DoorsAsk]string

// DoorsTelling: how an answer's words go on that tells the asker
// something they'd be told only for a reason: what is after it.
const DoorsTelling = ", telling "

// doorsTableRow: a row of the table's file: the same answer at each of
// the places, and why it may be, where it tells something (DoorsTelling).
type doorsTableRow struct {
	Door   string   `json:"door"`
	Asker  string   `json:"asker"`
	Places []string `json:"places"`
	Answer string   `json:"answer"`
	Why    string   `json:"why,omitempty"`
}

// ReadDoorsTable: the table of this file's text ({"about": …, "rows":
// [doorsTableRow, …]}); an ask written down twice fails the test, and an
// answer that tells something without its why (or a why of one that
// doesn't).
func ReadDoorsTable(t testing.TB, text []byte) DoorsTable {
	t.Helper()
	var file struct {
		About string
		Rows  []doorsTableRow
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&file); err != nil {
		t.Fatalf("the doors' table: %v", err)
	}
	table := DoorsTable{}
	for _, r := range file.Rows {
		if tells := strings.Contains(r.Answer, DoorsTelling); tells != (r.Why != "") {
			t.Errorf("the doors' table: %s by %s: %q with the why %q: an answer that tells something says why it may, no other", r.Door, r.Asker, r.Answer, r.Why)
		}
		for _, place := range r.Places {
			ask := DoorsAsk{r.Door, r.Asker, place}
			if _, twice := table[ask]; twice {
				t.Errorf("the doors' table has %+v twice", ask)
			}
			table[ask] = r.Answer
		}
	}
	return table
}

// Covers fails the test for each of asks the table has no answer to, and
// for each it has that is none of asks: a new door is written down, one
// that went is taken out.
func (d DoorsTable) Covers(t testing.TB, asks []DoorsAsk) {
	t.Helper()
	asked := map[DoorsAsk]bool{}
	for _, ask := range asks {
		if asked[ask] {
			t.Errorf("%+v is asked twice", ask)
		}
		asked[ask] = true
		if _, ok := d[ask]; !ok {
			t.Errorf("the doors' table has no answer to %+v", ask)
		}
	}
	for ask := range d {
		if !asked[ask] {
			t.Errorf("the doors' table has %+v, which no probe asks", ask)
		}
	}
}

// Holds fails the test where got isn't the table's answer to ask, with
// the row as the table would have it.
func (d DoorsTable) Holds(t testing.TB, ask DoorsAsk, got string) {
	t.Helper()
	want, ok := d[ask]
	if ok && got == want {
		return
	}
	var row bytes.Buffer
	e := json.NewEncoder(&row)
	e.SetEscapeHTML(false)
	if err := e.Encode(doorsTableRow{Door: ask.Door, Asker: ask.Asker, Places: []string{ask.Place}, Answer: got}); err != nil {
		t.Fatal(err)
	}
	t.Errorf("the doors' table says %q; answered: %s", want, bytes.TrimSpace(row.Bytes()))
}
