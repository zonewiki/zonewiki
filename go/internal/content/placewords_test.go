package content

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// placeAnswers: what a place answers, each question of place in place.go,
// membership.go and access.go
// that code outside the access code asks, every function of placewords.go
// that takes a place (PageSeenBy and PageMark, which take a slug, are
// TestWhoSeesAPageInWords'), and the uploads' paths, for one asker where
// the answer is theirs (PlaceCrumb).
type placeAnswers struct {
	personal, forMembers   bool
	author                 string
	listsOwner             access.Owner
	from                   string // access.NewFrom
	home                   string
	uploads                string // "": it keeps none
	indexName              string
	who, opens, name, icon string
	mark                   [2]string
	private                bool // access.MarkedAs
	group                  string
	linkClass, linkTitle   string
	label                  string       // FolderLabel of the folder dir
	crumb                  access.Crumb // PlaceCrumb's; Label "": none
	homeText               string
	uploadRel, uploadURL   string
	uploadDir              string // relative to the wiki
}

func answersOf(cn *Content, p place.Place, user access.Asker, dir string) placeAnswers {
	a := placeAnswers{personal: p.Personal(), forMembers: p.ForMembers(), author: p.Author(), listsOwner: p.ListsOwner(),
		from: access.NewFrom(p), home: p.Home(), indexName: p.IndexName(), who: cn.PlaceWho(p).String(), opens: cn.WhoOpens(p),
		name: access.PlaceName(p), icon: access.PlaceIcon(p), label: cn.FolderLabel(p, dir), homeText: access.HomeText(p),
		uploadRel: pagefiles.UploadRel(p, "a b.png"), uploadURL: pagefiles.UploadURL(p, "a b.png")}
	if folder, ok := p.Uploads(); ok {
		a.uploads = folder
	}
	a.mark[0], a.mark[1] = cn.PlaceMark(p)
	a.private, a.group, _ = access.MarkedAs(p)
	a.linkClass, a.linkTitle = access.LinkMark(p)
	if c, ok := cn.PlaceCrumb(p, user); ok {
		a.crumb = c
	}
	if d := cn.UploadDir(p); d != "" {
		rel, _ := filepath.Rel(cn.Cfg.Data, d)
		a.uploadDir = filepath.ToSlash(rel)
	}
	return a
}

// What every reader of a place sees of the tasks a page there names
// (TasksEveryReaderSees, for the search index): a private page's
// user's own alone, never by way of a space, the main space neither (a
// connection of theirs may be given their private place alone); a page of
// the main space the shared ones; a made space's none (a connection given
// it alone may lack the main space); before naming, in spaces/ none.
func TestWhatEveryReaderOfAPlaceSees(t *testing.T) {
	t.Parallel()
	slugs := []string{"notes/x", "spaces/~/alice/x", "Spaces/~/Alice/x", "spaces/~/bob/x", "spaces/~/zed/x", "spaces/~/x",
		"spaces/dev/x", "spaces/ops/x", "spaces/nobody/x", "spaces/Not_A_Group/x"}
	seen := func(cn *Content, slug string, tasks []*access.Task) []string {
		refs := make([]string, 0, 2*len(tasks)+1)
		for _, task := range tasks {
			refs = append(refs, task.ID, task.ID[:8])
		}
		got := []string{}
		for ref, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), append(refs, "ffffffffffff")) {
			if task == nil {
				continue // what it names isn't seen, or isn't there
			}
			got = append(got, task.Title+" by "+map[bool]string{true: "id", false: "start"}[len(ref) > 8])
		}
		slices.Sort(got)
		return got
	}

	t.Run("not named yet", func(t *testing.T) {
		cn := testContent(t, nil)
		tasks := []*access.Task{newTestTask(t, cn, "alice", "A task", false), newTestTask(t, cn, "bob", "Another", false)}
		for _, slug := range slugs[1:] {
			if got, want := seen(cn, slug, tasks), []string{}; !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", slug, got, want)
			}
		}
	})
	t.Run("with users", func(t *testing.T) {
		cn := testContent(t, nil)
		withGroups(t, cn, nil, "alice:dev", "bob:ops", "carol:dev")
		devList, err := cn.CreateListOp(access.AsUser("alice"), "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		opsList, err := cn.CreateListOp(access.AsUser("bob"), "opswork", false, false, "ops", "")
		if err != nil {
			t.Fatal(err)
		}
		tasks := []*access.Task{newTestTask(t, cn, "alice", "Shared", false), newTestTask(t, cn, "alice", "Alice's", true),
			newTestTask(t, cn, "bob", "Bob's", true), newTestTask(t, cn, "alice", "Dev's", false, "list", devList),
			newTestTask(t, cn, "bob", "Ops's", false, "list", opsList)}
		alices := []string{"Alice's by id", "Alice's by start"}
		want := map[string][]string{"notes/x": {"Shared by id", "Shared by start"}, "spaces/~/alice/x": alices, "Spaces/~/Alice/x": alices,
			"spaces/~/bob/x": {"Bob's by id", "Bob's by start"}}
		for _, when := range []string{"alice in dev", "alice in no group"} {
			if when == "alice in no group" {
				withGroups(t, cn, nil, "alice", "bob:ops", "carol:dev")
			}
			for _, slug := range slugs {
				w := want[slug]
				if w == nil {
					w = []string{}
				}
				if got := seen(cn, slug, tasks); !slices.Equal(got, w) {
					t.Errorf("%s, %s: %v, want %v", when, slug, got, w)
				}
			}
		}
	})
}

// The three answers of what every reader of a place sees of the tasks a
// page there names (TasksEveryReaderSees), pinned case by case as they were
// before access kept only who asks (EveryReaderAsk) and the tasks the rest:
// a personal place its user's own private tasks, asked as that user given no
// space (not the shared task, not their group's list's); the main space and
// the guide the shared task alone, while every reader there is in the main
// space, and the guide none once the main space is narrowed; any other place
// (a made space, no one's) none.
func TestTasksEveryReaderSeesByPlaceKind(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice:dev", "bob:ops", "dana:admins")
	devList, err := cn.CreateListOp(access.AsUser("alice"), "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	tasks := []*access.Task{newTestTask(t, cn, "alice", "Shared", false), newTestTask(t, cn, "alice", "Alice's", true),
		newTestTask(t, cn, "bob", "Bob's", true), newTestTask(t, cn, "alice", "Dev's", false, "list", devList)}
	refs := []string{}
	for _, task := range tasks {
		refs = append(refs, task.ID)
	}
	seen := func(slug string) string {
		got := []string{}
		for _, task := range cn.TasksEveryReaderSees(cn.PlaceOf(slug), refs) {
			if task != nil {
				got = append(got, task.Title)
			}
		}
		slices.Sort(got)
		return strings.Join(got, "|")
	}
	if !cn.PlaceOf("wiki-guide").WikiGuide() {
		t.Fatal("wiki-guide is not the guide's place")
	}
	for _, c := range []struct{ when, slug, want string }{
		{"open", "spaces/~/alice/x", "Alice's"},
		{"open", "spaces/~/bob/x", "Bob's"},
		{"open", "notes/x", "Shared"},
		{"open", "wiki-guide", "Shared"},
		{"open", "spaces/dev/x", ""},
		{"open", "spaces/nobody/x", ""},
		{"narrowed", "spaces/~/alice/x", "Alice's"},
		{"narrowed", "notes/x", "Shared"},
		{"narrowed", "wiki-guide", ""},
		{"narrowed", "spaces/dev/x", ""},
	} {
		if c.when == "narrowed" && cn.Within(cn.PlaceOf("wiki-guide"), place.Everyone()) {
			writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
		}
		if got := seen(c.slug); got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.when, c.slug, got, c.want)
		}
	}
}
