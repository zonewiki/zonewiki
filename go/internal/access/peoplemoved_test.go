package access

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/tasksyntax"
)

// peopleUsers: the users peopleAccess may make, A–Z.
var peopleUsers = []string{"alice", "bob", "carol", "dana", "erin", "frank", "gus", "hana", "ivan", "jo",
	"kim", "lea", "max", "nia", "oli", "pia", "quin", "rosa", "sam", "tia"}

// peopleLeaves: the groups peopleAccess's users are named in.
var peopleLeaves = []string{"dev", "ops", "design", "sales", "legal", "qa"}

// peopleAccess: a wiki of generated settings, the same for a seed: users of
// every role, some disabled, some waiting for approval, each in up to two
// groups; groups of groups (eng of dev and qa, biz of sales and legal, all
// of eng, biz and design, void of hollow, which nobody is in), owners who
// are in no group they own, a group nobody is in; a main space narrowed to all and a user; made spaces
// naming users, groups, a group there is none of, everyone and admins,
// as writers and owners; a space whose file can't be read and an ended
// one; and pages in the main space, in spaces and in a personal space.
func peopleAccess(t *testing.T, seed uint64) *Access {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 7))
	hash := people.HashPassword("pw")
	pick := func(from []string) string { return from[r.IntN(len(from))] }
	var b strings.Builder
	for _, n := range peopleUsers {
		fmt.Fprintf(&b, "[user %s]\npassword = %s\n", n, hash)
		switch r.IntN(10) {
		case 0, 1:
			b.WriteString("role = admin\n")
		case 2, 3:
			b.WriteString("role = viewer\n")
		}
		switch r.IntN(10) {
		case 0:
			b.WriteString("disabled = yes\n")
		case 1:
			b.WriteString("pending = yes\n")
		}
		var groups []string
		for range r.IntN(3) {
			groups = append(groups, pick(peopleLeaves))
		}
		if len(groups) > 0 {
			fmt.Fprintf(&b, "groups = %s\n", strings.Join(groups, ", "))
		}
	}
	fmt.Fprintf(&b, "[group eng]\nincludes = dev, qa\nowners = %s\n[group biz]\nincludes = sales, legal\n"+
		"[group all]\nincludes = eng, biz, design\n[group empty]\nowners = %s\n[group void]\nincludes = hollow\n", pick(peopleUsers), pick(peopleUsers))
	ac, _ := configAccess(t, b.String())
	writeSpace(t, ac, place.MainSpaceFile, "members = @all:writes, admins:owns, "+pick(peopleUsers)+":writes\n")
	who := append(slices.Clone(peopleUsers), "@dev", "@ops", "@design", "@sales", "@legal", "@qa", "@eng", "@biz", "@all", "@empty",
		"@void", "@hollow", "@ghost", "everyone", "admins")
	for i := range 8 {
		var entries []string
		for range 1 + r.IntN(4) {
			role := "writes"
			if r.IntN(3) == 0 {
				role = "owns"
			}
			if w := pick(who); w != "everyone" || role == "writes" {
				entries = append(entries, w+":"+role)
			}
		}
		writeSpace(t, ac, fmt.Sprintf("s%d", i), "members = "+strings.Join(entries, ", ")+"\n")
	}
	writeSpace(t, ac, "broken", "members = @dev:writes, alice:owns\nbogus = 1\n")
	writeSpace(t, ac, "gone", "members = @dev:writes, alice:owns\nended = yes\n")
	for _, slug := range []string{"index", "spaces/s0/index", "spaces/s1/notes", "spaces/~/alice/mine"} {
		p := filepath.Join(ac.Cfg.Data, slug+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Page\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ac
}

// mustParse: text read as a settings file.
func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// naivePeopleMoved: PeopleMoved as it was worked out for each list: every
// user sorted, and each asked of both settings for each entry.
func naivePeopleMoved(before, after *people.Settings, was, now people.Space) (cameIn, left []string) {
	users := tasksyntax.SortedKeys(after.Users)
	for _, u := range tasksyntax.SortedKeys(before.Users) {
		if after.Users[u] == nil {
			users = append(users, u)
		}
	}
	touched := false
	for i, e := range now.Entries {
		g, isGroup := strings.CutPrefix(e.Who, "@")
		old, _ := strings.CutPrefix(was.Entries[i].Who, "@")
		touched = touched || slices.ContainsFunc(users, func(u string) bool {
			if isGroup {
				return before.MemberOf(u, old) != after.MemberOf(u, g)
			}
			return e.Who == place.AdminsEntry && before.IsAdmin(u) != after.IsAdmin(u)
		})
	}
	if !touched {
		return nil, nil
	}
	then, list := people.ListOf(was), people.ListOf(now)
	for _, u := range users {
		in := before.Users[u] != nil && people.MembershipAs(then.RoleIn(before, u)).In()
		switch is := after.Users[u] != nil && people.MembershipAs(list.RoleIn(after, u)).In(); {
		case is && !in:
			cameIn = append(cameIn, u)
		case in && !is:
			left = append(left, u)
		}
	}
	slices.Sort(cameIn)
	slices.Sort(left)
	return cameIn, left
}

// Whom a change of the settings brings into each space's list and takes
// out of it, with the change worked out once (peopleChange), is whom it
// was worked out for each list anew, for changes of every kind (a group's
// people, a role, a user disabled, removed, a group made of another, a
// group renamed, nothing); where no group's people and no admin change,
// no list is looked at.
func TestPeopleMovedIsWorkedOutOnceAsAnew(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		ac := peopleAccess(t, seed)
		b, err := os.ReadFile(ac.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		load := func(f *settingsfile.File) *people.Settings {
			t.Helper()
			parsed, err := people.ParseConfig(f.Text())
			if err != nil {
				t.Fatal(err)
			}
			s, err := people.LoadSettings(parsed)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		before := load(mustParse(t, string(b)))
		spaces := ac.Settings().Spaces().ByName()
		if m := ac.Settings().Spaces().MainKept(); m != nil {
			spaces = append(spaces, m)
		}
		lines := 0
		for i, c := range []struct {
			edit    func(f *settingsfile.File)
			renamed map[string]string
		}{
			{func(f *settingsfile.File) { f.Set("alice", "groups", "sales") }, nil},
			{func(f *settingsfile.File) { f.Set("bob", "role", "admin"); f.Set("carol", "role", "editor") }, nil},
			{func(f *settingsfile.File) { f.Set("dana", "disabled", "yes"); f.Unset("erin", "disabled") }, nil},
			{func(f *settingsfile.File) { f.RemoveUser("frank"); f.RemoveUser("gus") }, nil},
			{func(f *settingsfile.File) { f.SetGroup("biz", "includes", "sales, legal, qa") }, nil},
			{func(f *settingsfile.File) { f.RenameGroup("eng", "build") }, map[string]string{"eng": "build"}},
			{func(f *settingsfile.File) { f.Set("hana", "email-pending", "hana@example.org") }, nil},
		} {
			f := mustParse(t, string(b))
			c.edit(f)
			after := load(f)
			change := people.NewPeopleChange(before, after)
			moves := change.MovesAny(c.renamed)
			for _, k := range spaces {
				was, now := k.Space, k.Space
				now.Entries = slices.Clone(k.Entries)
				for j, e := range now.Entries {
					if g, ok := strings.CutPrefix(e.Who, "@"); ok && c.renamed[g] != "" {
						now.Entries[j].Who = "@" + c.renamed[g]
					}
				}
				wantIn, wantLeft := naivePeopleMoved(before, after, was, now)
				var gotIn, gotLeft []string
				if moves {
					gotIn, gotLeft = people.PeopleMoved(change, was, now)
				}
				if !slices.Equal(gotIn, wantIn) || !slices.Equal(gotLeft, wantLeft) {
					t.Errorf("seed %d, change %d, %s: came in %q, left %q; anew %q, %q", seed, i, k.Name, gotIn, gotLeft, wantIn, wantLeft)
				}
				lines += len(wantIn) + len(wantLeft)
			}
			if i == 6 && moves {
				t.Errorf("seed %d: a change of no group's people and no admin has lists looked at", seed)
			}
		}
		if lines == 0 {
			t.Errorf("seed %d: no change moved anyone", seed)
		}
	}
}
