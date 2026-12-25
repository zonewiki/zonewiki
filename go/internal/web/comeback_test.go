package web

import (
	"errors"
	"fmt"
	"testing"

	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/shared"
)

// What a check answers comes back as what it is: a question with its yes
// and beside it the refusal only the landing knew, by its code; a refusal
// alone, the names' own before the landing's; the landing's alone where the
// check refuses nothing or fails.
func TestComebackOfTellsARefusalFromAQuestion(t *testing.T) {
	t.Parallel()
	ask := &shared.AskError{Said: said.Message("Move it to %s?").With("Ops"), Facts: "who sees it"}
	refused := refusal.Refuse(said.Message("%s is taken"), "ops/a")
	changed := pages.ErrMoveChangedMeanwhile.Error()
	for _, c := range []struct {
		name string
		err  error
		code string
		want comeback
	}{
		{"nothing", nil, "", comeback{}},
		{"a question", ask, "", comeback{Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a question wrapped", fmt.Errorf("check: %w", ask), "", comeback{Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a refusal", refused, "", comeback{Refused: "ops/a is taken"}},
		{"the landing's", nil, "changed", comeback{Refused: changed}},
		{"a question and the landing's", ask, "changed", comeback{Refused: changed, Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a refusal and the landing's", refused, "changed", comeback{Refused: "ops/a is taken"}},
		{"a code not on the list", nil, "Send your password", comeback{}},
		{"a failure", errors.New("disk"), "", comeback{}},
		{"a failure and the landing's", errors.New("disk"), "changed", comeback{Refused: changed}},
	} {
		if got := comebackOf(c.err, "ops/a", c.code); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A list's dialog says all in one line, the landing's refusal first, and
// nothing of a list that isn't there, isn't theirs or stays as it is.
func TestListAskSaysTheLandingsRefusalFirst(t *testing.T) {
	t.Parallel()
	ask := &shared.AskError{Said: said.Message("Show it to %s?").With("Ops")}
	taken := said.Message("That name is taken")
	changed := pages.ErrMoveChangedMeanwhile.Error()
	for _, c := range []struct {
		name          string
		err           error
		code          string
		said, confirm string
	}{
		{"nothing", nil, "", "", ""},
		{"a question", ask, "", "Show it to Ops?", ask.Confirm("Ops")},
		{"a refusal", refusal.Refuse(taken), "", "That name is taken", ""},
		{"the landing's", nil, "changed", changed, ""},
		{"a question and the landing's", ask, "changed", changed + " Show it to Ops?", ask.Confirm("Ops")},
		{"a refusal and the landing's", refusal.Refuse(taken), "changed", changed + " That name is taken", ""},
		{"unchanged", refusal.RefuseAs(refusal.RefusedUnchanged, taken), "changed", "", ""},
		{"not there", refusal.RefuseAs(refusal.RefusedNotFound, taken), "changed", "", ""},
		{"only read", refusal.RefuseAs(refusal.RefusedReadOnly, taken), "changed", "", ""},
		{"a failure", errors.New("disk"), "changed", "", ""},
	} {
		if said, confirm := listAsk(c.err, "Ops", c.code); said != c.said || confirm != c.confirm {
			t.Errorf("%s: %q %q, want %q %q", c.name, said, confirm, c.said, c.confirm)
		}
	}
}
