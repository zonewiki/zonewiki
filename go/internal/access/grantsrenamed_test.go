package access

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// grantsRenamedSpaces: the spaces of each connection in the file b, by id
// (nil: every space).
func grantsRenamedSpaces(t *testing.T, b []byte) map[string]*[]string {
	t.Helper()
	var all []Grant
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatalf("the renamed file doesn't read: %v\n%s", err, b)
	}
	out := map[string]*[]string{}
	for _, g := range all {
		out[g.ID] = g.Spaces
	}
	return out
}

// The format's --rename: two spaces swap names in one pass, an expired
// connection is renamed and kept, one kept before spaces (the "groups"
// key) is read as its spaces and written renamed, and null (every space)
// stays null; the file is written as ChangeGrants writes it.
func TestGrantsRenamedSwapsKeepsExpiredAndNull(t *testing.T) {
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	b := []byte(`[
		{"id": "swap", "spaces": ["alpha", "beta", "gamma"]},
		{"id": "expired", "spaces": ["alpha"], "access_expires": "` + past + `", "refresh_expires": "` + past + `"},
		{"id": "legacy", "groups": ["beta", "admins"]},
		{"id": "every", "spaces": null},
		{"id": "neither"}
	]`)
	swap := func(name string) string {
		switch name {
		case "alpha":
			return "beta"
		case "beta":
			return "alpha"
		}
		return name
	}
	out, err := GrantsRenamed(b, swap)
	if err != nil {
		t.Fatal(err)
	}
	got := grantsRenamedSpaces(t, out)
	want := map[string][]string{"swap": {"beta", "alpha", "gamma"}, "expired": {"beta"}, "legacy": {"alpha", "main"}}
	for id, spaces := range want {
		if got[id] == nil || !slices.Equal(*got[id], spaces) {
			t.Errorf("%s: spaces %v, want %v", id, got[id], spaces)
		}
	}
	for _, id := range []string{"every", "neither"} {
		if s, ok := got[id]; !ok || s != nil {
			t.Errorf("%s: spaces %v (kept %v), want null, every space", id, s, ok)
		}
	}
	if strings.Contains(string(out), `"groups"`) || !strings.HasSuffix(string(out), "]\n") || !strings.HasPrefix(string(out), "[\n  {") {
		t.Errorf("not written as ChangeGrants writes it:\n%s", out)
	}
}

// A file that doesn't read as the connections is an error, never read as
// none; an empty list stays an empty list.
func TestGrantsRenamedRefusesWhatDoesntRead(t *testing.T) {
	same := func(name string) string { return name }
	if _, err := GrantsRenamed([]byte(`{"id": "x"}`), same); err == nil {
		t.Error("an object read as the connections")
	}
	if _, err := GrantsRenamed([]byte(`[{"spaces": ["no space"]}]`), same); err == nil {
		t.Error("a name no space can have read as a connection's")
	}
	if out, err := GrantsRenamed([]byte(`null`), same); err != nil || string(out) != "[]\n" {
		t.Errorf("null gave %q, %v; want an empty list", out, err)
	}
}
