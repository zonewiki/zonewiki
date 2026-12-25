package tasklogic

import (
	"encoding/json"
	"slices"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
)

// A task's date: null or "" is none; a day of one or two digits for the
// month and the day (a space before a day of one, as strptime took it) is
// kept as YYYY-MM-DD, zero-padded; what is no day, or no string, is
// refused in the API's words.
func TestValidateDate(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		`null`: "", `""`: "",
		`"2025-06-15"`: "2025-06-15", `"2026-1-5"`: "2026-01-05", `"2026-1- 3"`: "2026-01-03",
		`"2026-2-9"`: "2026-02-09", `"2025-12-1"`: "2025-12-01", `"2096-02-29"`: "2096-02-29",
	} {
		if got, err := ValidateDate(json.RawMessage(raw)); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		`"not-a-date"`, `"31-12-2025"`, `"20-07-2026"`, `"2026-2-30"`, `"2026-13-1"`, `"2026-0-5"`, `"26-1-5"`,
		`"2026-001-05"`, `"2026-1-5 "`, `"2026-1-  5"`, `"2099-02-29"`, `20990101`, `true`, `["2026-01-05"]`,
	} {
		if got, err := ValidateDate(json.RawMessage(raw)); !tlSays(err, refusal.RefusedInvalid, "Invalid date format, expected YYYY-MM-DD") {
			t.Errorf("%s: %q %v, want refused", raw, got, err)
		}
	}
}

// A write's text fields, flags, tag lists and ids: what isn't of the
// field's kind is refused by the field's name.
func TestTheFieldsOfAWrite(t *testing.T) {
	t.Parallel()
	if s, err := AsStr(json.RawMessage(`"T"`), "title"); err != nil || s != "T" {
		t.Errorf("a title: %q %v", s, err)
	}
	for _, raw := range []string{`5`, `["x"]`, `null`} {
		if _, err := AsStr(json.RawMessage(raw), "description"); !tlSays(err, refusal.RefusedInvalid, "description must be a string") {
			t.Errorf("description %s: %v, want refused", raw, err)
		}
	}
	for raw, want := range map[string]bool{`true`: true, `false`: false} {
		if b, err := AsBool(json.RawMessage(raw), "keep"); err != nil || b != want {
			t.Errorf("keep %s: %v %v", raw, b, err)
		}
	}
	for field, raw := range map[string]string{"completed": `1`, "wont_do": `"yes"`, "skip": `null`, "keep": `0`} {
		if _, err := AsBool(json.RawMessage(raw), field); !tlSays(err, refusal.RefusedInvalid, field+" must be true or false") {
			t.Errorf("%s %s: %v, want refused", field, raw, err)
		}
	}
	if _, err := AsInt(json.RawMessage(`0.5`), "idx"); !tlSays(err, refusal.RefusedInvalid, "idx must be an integer") {
		t.Errorf("idx 0.5: %v, want refused", err)
	}
	if n, err := AsInt(json.RawMessage(`"0"`), "idx"); err != nil || n != 0 {
		t.Errorf(`idx "0": %d %v`, n, err)
	}
	for raw, want := range map[string][]string{
		`"a, b,,c"`: {"a", "b", "c"}, `["work", " urgent ", ""]`: {"work", "urgent"}, `[]`: {},
	} {
		if got, err := AsStrList(json.RawMessage(raw), "tags"); err != nil || !slices.Equal(got, want) {
			t.Errorf("tags %s: %q %v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{`7`, `[1, 2]`, `[1]`, `null`} {
		if _, err := AsStrList(json.RawMessage(raw), "add"); !tlSays(err, refusal.RefusedInvalid, "add must be a list of strings") {
			t.Errorf("add %s: %v, want refused", raw, err)
		}
	}
	if ids, err := IDList(tlObj(t, `{"ids": ["a", "b"]}`)); err != nil || !slices.Equal(ids, []string{"a", "b"}) {
		t.Errorf("ids: %q %v", ids, err)
	}
	if ids, err := IDList(tlObj(t, `{}`)); err != nil || len(ids) != 0 {
		t.Errorf("no ids: %q %v", ids, err)
	}
	for _, body := range []string{`{"ids": [{"id": "x"}]}`, `{"ids": "x"}`, `{"ids": [1]}`, `{"ids": ["a", ""]}`} {
		if _, err := IDList(tlObj(t, body)); !tlSays(err, refusal.RefusedInvalid, "ids must be a list of task ids") {
			t.Errorf("%s: %v, want refused", body, err)
		}
	}
}

// The status a write asks for: one, whatever its fields; two different
// ones are refused, and false beside one of them is a status too, but
// skip's, which asks for nothing.
func TestStatusAskedIsOneStatus(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]Status{
		`{}`: StatusNone, `{"title": "x"}`: StatusNone, `{"skip": false}`: StatusNone,
		`{"skip": true}`: StatusSkip, `{"wont_do": true}`: StatusWontDo, `{"completed": true}`: StatusDone,
		`{"wont_do": false}`: StatusOpen, `{"completed": false}`: StatusOpen, `{"wont_do": false, "completed": false}`: StatusOpen,
		`{"skip": false, "completed": true}`: StatusDone,
	} {
		if got, err := StatusAsked(statusAskedData(raw)); err != nil || got != want {
			t.Errorf("%s: %v, %v, want %v", raw, got, err, want)
		}
	}
	for raw, says := range map[string]string{
		`{"wont_do": true, "completed": true}`:               string(msgTaskTwoStatuses),
		`{"wont_do": false, "completed": true}`:              string(msgTaskTwoStatuses),
		`{"wont_do": true, "completed": false}`:              string(msgTaskTwoStatuses),
		`{"skip": true, "completed": true}`:                  string(msgTaskTwoStatuses),
		`{"skip": true, "wont_do": false}`:                   string(msgTaskTwoStatuses),
		`{"skip": true, "wont_do": true, "completed": true}`: string(msgTaskTwoStatuses),
		`{"skip": null}`:                                     "skip must be true or false", `{"completed": 1}`: "completed must be true or false",
	} {
		got, err := StatusAsked(statusAskedData(raw))
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != says || got != StatusNone {
			t.Errorf("%s: %v, %v, want %q", raw, got, err, says)
		}
	}
}

// statusAskedData: a write's fields from their JSON.
func statusAskedData(raw string) jsonobj.Obj {
	data, _ := jsonobj.As[jsonobj.Obj](json.RawMessage(raw))
	return data
}
