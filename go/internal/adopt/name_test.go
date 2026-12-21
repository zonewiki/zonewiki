package adopt

import (
	"errors"
	"testing"

	"zonewiki/internal/reformat"
)

// TestAdoptKeyKind: each syntactic row of design-8 4.3: a made space's
// name, a private space's and a personal space's key are told apart;
// every other FOLDER is refused with the word name.
func TestAdoptKeyKind(t *testing.T) {
	for key, want := range map[string]string{
		"dev": KindMade, "garden-2": KindMade,
		"~/alice/journal": KindPrivate, "~/alice/home": KindPersonal,
	} {
		if got, err := KeyKind(key); got != want || err != nil {
			t.Errorf("KeyKind(%q) = %q, %v; want %q", key, got, err, want)
		}
	}
	for _, key := range []string{
		"", "main", "spaces", "groups", "home", "Dev", "dev/", "/dev", "dev/notes", "../dev", "dev/..", "./dev",
		"_tasks", ".zone", "private", "everyone", "admins", "shared",
		"~", "~/alice", "~/alice/", "~/Alice/journal", "~/alice/index", "~/alice/journal/x", "~/../journal", "~alice/journal",
	} {
		_, err := KeyKind(key)
		var r reformat.Refusal
		if !errors.As(err, &r) || r.Word != "name" {
			t.Errorf("KeyKind(%q) = %v, want a name refusal", key, err)
		}
	}
}
