package wiki

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	s := wk.Settings()
	s.Users["erin"] = &User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &User{Name: "frank"}
	s.JoinGroups()
	return wk
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests.
func writeSpace(t *testing.T, wk *Wiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
}

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// spaceAskers: who asks, by a name for the tables.
func spaceAskers() map[string]access.Asker {
	return map[string]access.Asker{
		"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "carol": access.AsUser("carol"), "dana": access.AsUser("dana"),
		"vera": access.AsUser("vera"), "erin": access.AsUser("erin"), "frank": access.AsUser("frank"), "visitor": access.AsUser(store.Visitor),
		"zonewiki": {}, "stranger": access.AsUser("stranger"),
	}
}

// inSpace: who of spaceAskers is in the space name, A–Z, each with "!" when
// as its owner.
func inSpace(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := wk.Access.Member(access.SpacePlace(name), user); {
		case m.Owns():
			out = append(out, who+"!")
		case m.In():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, wk *Wiki, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, wk, s+".md")
	}
}
