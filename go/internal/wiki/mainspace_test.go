package wiki

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// inMain: who of spaceAskers is in the main space, A–Z, each with "!" when
// as its owner (inSpace's answer for it).
func inMain(t *testing.T, wk *Wiki) string {
	t.Helper()
	var out []string
	for who, user := range spaceAskers() {
		switch m := Everyone().member(wk, user); {
		case m.owns():
			out = append(out, who+"!")
		case m.in():
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// The main space takes in whom its file's entries name, as a made space's
// does, but its everyone is every asker: a public wiki's visitor and
// Zonewiki itself too, never a user who is disabled or waits for approval.
// Its first list (everyone:writes, admins:owns) is everyone's, the admins
// its owners; a list without everyone takes in no visitor and no
// Zonewiki.
func TestTheMainSpaceTakesInWhomItsFileNames(t *testing.T) {
	wk := spacesWiki(t)
	for _, c := range []struct{ members, want string }{
		{"everyone:writes, admins:owns", "alice bob dana! frank stranger vera visitor zonewiki"},
		{"everyone", "alice bob dana frank stranger vera visitor zonewiki"},
		{"@dev, admins:owns", "alice dana!"}, // carol disabled, erin waiting
		{"frank, admins:owns", "dana! frank"},
		{"admins:owns", "dana!"}, // off for everyone but its owners
		{"carol, erin:owns", ""}, // named or not, disabled and waiting are in no space
		{"", ""},
	} {
		writeSpace(t, wk, mainSpaceFile, "members = "+c.members+"\n")
		if got := inMain(t, wk); got != c.want {
			t.Errorf("members = %s: %q, want %q", c.members, got, c.want)
		}
	}
	if sp, ok := wk.MainSpace(); !ok || sp.Title != "Wiki" {
		t.Errorf("the main space's title by default: %+v", sp)
	}
	writeSpace(t, wk, mainSpaceFile, "title = Handbook\nmembers = everyone\n")
	if sp, _ := wk.MainSpace(); sp.Title != "Handbook" {
		t.Errorf("the main space's title: %q", sp.Title)
	}
}

// A main space whose file is missing or can't be read is no one's, never
// everyone's: no user, admin, visitor or Zonewiki itself sees or writes a
// page outside spaces/, and Within takes nothing to be within it but
// itself. Without users the file is asked nothing: everything is
// everyone's.
func TestAMainSpaceWithoutAFileIsNoOnes(t *testing.T) {
	wk := spacesWiki(t)
	writePages(t, wk, "plans", "notes/x")
	for name, text := range map[string]string{"missing": "", "unreadable": "members = everyone\nowner = dana\n"} {
		_ = os.Remove(wk.StatePath(spaceFilesDir, mainSpaceFile))
		if text != "" {
			writeSpace(t, wk, mainSpaceFile, text)
		}
		wk.takeSpacesNow()
		if got := inMain(t, wk); got != "" {
			t.Errorf("%s: %q in it", name, got)
		}
		for who, user := range spaceAskers() {
			if wk.CanSee(user, "plans") || wk.CanWrite(user, "notes/x") || wk.CanSeePath(user, "notes/x.md") || wk.CanSeePath(user, "_assets/a.png") {
				t.Errorf("%s: %s sees the main space", name, who)
			}
		}
		if Everyone().Within(wk, spacePlace("dev")) || (Place{OfUser, "alice"}).Within(wk, Everyone()) {
			t.Errorf("%s: within an empty list", name)
		}
	}
	bare := testWiki(t, nil)
	_ = os.Remove(bare.StatePath(spaceFilesDir, mainSpaceFile))
	bare.takeSpacesNow()
	if !bare.CanWrite(AsUser(""), "plans") || !bare.CanSee(AsUser(Visitor), "plans") {
		t.Error("without users the main space isn't everyone's")
	}
}

// Within goes by the main space's list as by any other: with everyone in
// it every place is within it; narrowed, a user's place is within it while
// its list takes the user in, a made space while every entry of its list
// is covered, and the main space is within itself whatever its list.
func TestWithinTheMainSpaceGoesByItsList(t *testing.T) {
	wk := spacesWiki(t)
	writeSpace(t, wk, "devs", "members = @dev:owns\n")
	writeSpace(t, wk, "all", "members = everyone\n")
	writeSpace(t, wk, mainSpaceFile, "members = @product, admins:owns\n")
	for _, c := range []struct {
		p, q Place
		want bool
	}{
		{Place{OfUser, "alice"}, Everyone(), true}, {Place{OfUser, "dana"}, Everyone(), true}, {Place{OfUser, "frank"}, Everyone(), false},
		{spacePlace("devs"), Everyone(), true}, {spacePlace("all"), Everyone(), false},
		{Everyone(), spacePlace("all"), true}, {Everyone(), spacePlace("devs"), false},
		{Everyone(), Everyone(), true}, {Place{Kind: OfNoOne}, Everyone(), false},
	} {
		if got := c.p.Within(wk, c.q); got != c.want {
			t.Errorf("%+v within %+v: %v, want %v", c.p, c.q, got, c.want)
		}
	}
}

// The main space's first list is written once: WriteMainSpace leaves a
// file that is there as it is, one that can't be read too, and says each
// write in .zone/spaces.log.
func TestTheMainSpacesFirstListIsWrittenOnce(t *testing.T) {
	wk := spacesWiki(t)
	_ = os.Remove(wk.StatePath(spaceFilesDir, mainSpaceFile))
	if err := wk.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(wk.StatePath(spaceFilesDir, mainSpaceFile))
	if string(b) != "members = everyone:writes, admins:owns\n" {
		t.Errorf("the first list: %q", b)
	}
	log, _ := os.ReadFile(wk.StatePath(spacesLogName))
	if !strings.Contains(string(log), `"space":"main","added":["everyone:writes","admins:owns"]`) {
		t.Errorf("the log: %s", log)
	}
	for _, text := range []string{"members = frank\n", "members = frank\nowner = dana\n"} {
		writeSpace(t, wk, mainSpaceFile, text)
		if err := wk.WriteMainSpace(""); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(wk.StatePath(spaceFilesDir, mainSpaceFile)); string(b) != text {
			t.Errorf("written over: %q", b)
		}
	}
}
