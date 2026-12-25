package wikitest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// doorsTableFails: a test that only notes what it is failed for.
type doorsTableFails struct {
	testing.TB
	said []string
}

func (f *doorsTableFails) Helper() {}

func (f *doorsTableFails) Errorf(format string, args ...any) {
	f.said = append(f.said, fmt.Sprintf(format, args...))
}

// The doors' table fails a test for a door it lacks, one no probe asks,
// one written down or asked twice, one that tells something without its
// why (or has one and tells nothing), and an answer that isn't its own,
// and for nothing else.
func TestDoorsTableFailsForWhatItLacks(t *testing.T) {
	text := `{"about": "x", "rows": [
		{"door": "GET /a", "asker": "bob", "places": ["dev", "home"], "answer": "404 not there"},
		{"door": "GET /b", "asker": "bob", "places": ["dev"], "answer": "200 answered"}]}`
	aDev, aHome, bDev := DoorsAsk{"GET /a", "bob", "dev"}, DoorsAsk{"GET /a", "bob", "home"}, DoorsAsk{"GET /b", "bob", "dev"}
	all := []DoorsAsk{aDev, aHome, bDev}
	table := ReadDoorsTable(t, []byte(text))
	for _, c := range []struct {
		name string
		do   func(f *doorsTableFails)
		want []string // what each failure says, in order
	}{
		{"every ask", func(f *doorsTableFails) { table.Covers(f, all) }, nil},
		{"a new door", func(f *doorsTableFails) { table.Covers(f, append(slices.Clone(all), DoorsAsk{"GET /c", "bob", "dev"})) }, []string{"no answer to {Door:GET /c"}},
		{"a door gone", func(f *doorsTableFails) { table.Covers(f, all[:2]) }, []string{"{Door:GET /b Asker:bob Place:dev}, which no probe asks"}},
		{"an ask twice", func(f *doorsTableFails) { table.Covers(f, append(slices.Clone(all), aDev)) }, []string{"asked twice"}},
		{"a row twice", func(f *doorsTableFails) {
			ReadDoorsTable(f, []byte(strings.Replace(text, `["dev"]`, `["dev", "dev"]`, 1)))
		}, []string{"{Door:GET /b Asker:bob Place:dev} twice"}},
		{"a telling row without its why", func(f *doorsTableFails) {
			ReadDoorsTable(f, []byte(strings.Replace(text, "200 answered", "200 answered, telling a task", 1)))
		}, []string{"GET /b by bob"}},
		{"a telling row with its why", func(f *doorsTableFails) {
			ReadDoorsTable(f, []byte(strings.Replace(text, `200 answered"`, `200 answered, telling a task", "why": "x"`, 1)))
		}, nil},
		{"a why of nothing told", func(f *doorsTableFails) {
			ReadDoorsTable(f, []byte(strings.Replace(text, `200 answered"`, `200 answered", "why": "x"`, 1)))
		}, []string{"GET /b by bob"}},
		{"its answer", func(f *doorsTableFails) { table.Holds(f, aHome, "404 not there") }, nil},
		{"another answer", func(f *doorsTableFails) { table.Holds(f, aHome, "200 <answered>") },
			[]string{`says "404 not there"; answered: {"door":"GET /a","asker":"bob","places":["home"],"answer":"200 <answered>"}`}},
		{"no row, no answer", func(f *doorsTableFails) { table.Holds(f, DoorsAsk{"GET /c", "bob", "dev"}, "") }, []string{`{"door":"GET /c"`}},
	} {
		f := &doorsTableFails{TB: t}
		c.do(f)
		if len(f.said) != len(c.want) {
			t.Errorf("%s: failed for %q, want %q", c.name, f.said, c.want)
			continue
		}
		for i, want := range c.want {
			if !strings.Contains(f.said[i], want) {
				t.Errorf("%s: failed for %q, want %q", c.name, f.said[i], want)
			}
		}
	}
}
