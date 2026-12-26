package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const (
	groupFormsBuildID = "00112233445566aa"
	groupFormsRefused = "Nothing was changed: "
)

// groupFormsWiki: ann's groups dev and ops, from before ids, bob's design,
// build, which has an id and which ann and carl are in, and product, made of
// build and dev; alice is an admin. do asks as the user named, w's page where form is nil.
func groupFormsWiki(t *testing.T) (*wiki.Wiki, func(who, target string, form url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	hash := people.HashPassword("pw")
	user := func(name, more string) string { return "[user " + name + "]\npassword = " + hash + "\n" + more }
	wk, _ := wikitest.ConfigWikiSpaces(t, user("alice", "role = admin\n")+user("ann", "groups = build, dev\n")+user("bob", "")+
		user("carl", "groups = build\n")+user("rob", "")+
		"[group dev]\nowners = ann\n[group ops]\nowners = ann\n[group design]\nowners = bob\n[group build]\nowners = ann\nid = "+
		groupFormsBuildID+"\n[group product]\nincludes = build, dev\n", map[string]string{"team": "title = Team\nmembers = alice:owns, @dev:writes\n"})
	h := web(wk).NewHandler()
	return wk, func(who, target string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", target, nil)
		if form != nil {
			r = httptest.NewRequest("POST", target, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", formBodyKind)
			r.Header.Set(pageUserHeader, who)
		}
		r.Host = "localhost"
		r.AddCookie(gateSession(t, wk, who))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

var (
	groupFormsForm  = regexp.MustCompile(`(?s)<form method="post" action="([^"]+)"[^>]*>(.*?)</form>`)
	groupFormsInput = regexp.MustCompile(`<input [^>]*?name="([^"]+)" value="([^"]*)"`)
)

// groupFormsOf: the form page has for action, as the browser would send it:
// of several (Manage…'s of what a group includes) the one of group.
func groupFormsOf(t *testing.T, page, action, group string) url.Values {
	t.Helper()
	for _, f := range groupFormsForm.FindAllStringSubmatch(page, -1) {
		form := url.Values{}
		for _, in := range groupFormsInput.FindAllStringSubmatch(f[2], -1) {
			form.Set(in[1], html.UnescapeString(in[2]))
		}
		if f[1] == action && (!form.Has("group") || form.Get("group") == group) {
			return form
		}
	}
	t.Fatalf("no form %s of %s on the page", action, group)
	return nil
}

// groupFormsKept: the settings and the lists, which a refused form leaves.
func groupFormsKept(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	all := ""
	for _, p := range []string{wk.Store.StatePath("config"), wk.Store.StatePath("spaces", "team")} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all += string(b)
	}
	return all
}

// groupFormsAll: each form that says what it was opened for, and what the
// admin alice makes of it.
var groupFormsAll = map[string]struct {
	page, action, group string
	set                 url.Values
}{
	"people":   {"/groups", "/groups/dev/people", "dev", url.Values{"people": {"ann, bob"}}},
	"rename":   {"/groups", "/groups/dev/rename", "dev", url.Values{"name": {"crew"}}},
	"remove":   {"/groups", "/groups/dev/remove", "dev", nil},
	"includes": {"/groups", "/groups/includes", "dev", url.Values{"includes": {"design"}}},
	"included": {"/groups", "/groups/includes", "product", url.Values{"includes": {"dev, design"}}},
	"user":     {"/admin/users", "/admin/users/ann/groups", "", url.Values{"groups": {"dev, design"}}},
}

// A form saves what it was opened for, and nothing once dev is another
// group, whoever made that and even where it is alike in all it says, or
// once its people, owners or groups are others: then the page says so, as
// it is now, and neither the settings nor a list changes.
func TestAFormOfAGroupActsOnWhatItWasOpenedFor(t *testing.T) {
	t.Parallel()
	type step struct {
		who, target string
		form        url.Values
	}
	rename := func(from, to string) step {
		return step{"ann", "/groups/" + from + "/rename", url.Values{"name": {to}}}
	}
	swap := []step{rename("dev", "tmp"), rename("build", "dev"), rename("tmp", "build")}
	made := func(who string) step { return step{who, "/groups", url.Values{"name": {"dev"}, "people": {""}}} }
	for since, c := range map[string]struct {
		before []step // made before the form is opened
		steps  []step
		passes []string // the forms it doesn't concern
	}{
		"nothing":                          {nil, nil, []string{"people", "rename", "remove", "includes", "included", "user"}},
		"renamed, and rob's dev":           {nil, []step{rename("dev", "crewed"), made("rob")}, nil},
		"renamed, and ann's, alike":        {nil, []step{rename("dev", "crewed"), made("ann")}, nil},
		"two groups from before ids moved": {nil, []step{rename("dev", "crewed"), rename("ops", "dev")}, nil},
		"dev and build swapped":            {swap, swap, nil},
		"dev, without an id, and build":    {nil, swap, nil},
		"its people changed": {nil, []step{{"ann", "/groups/dev/people", url.Values{"people": {"ann, carl"}, "owners": {"ann"}}}},
			[]string{"rename", "remove", "includes", "included", "user"}},
		"its owners changed": {nil, []step{{"ann", "/groups/dev/people", url.Values{"people": {"ann"}, "owners": {"ann, carl"}}}},
			[]string{"rename", "remove", "includes", "included", "user"}},
		"what it includes changed": {nil, []step{{"alice", "/groups/includes", url.Values{"group": {"dev"}, "includes": {"ops"}}}},
			[]string{"people", "rename", "remove", "included", "user"}},
	} {
		for name, f := range groupFormsAll {
			t.Run(since+"/"+name, func(t *testing.T) {
				t.Parallel()
				wk, do := groupFormsWiki(t)
				take := func(steps []step) {
					for _, s := range steps {
						sent := s.form
						if s.target != "/groups" { // by the form as it is then
							sent = groupFormsOf(t, do(s.who, "/groups", nil).Body.String(), s.target, s.form.Get("group"))
							for k, v := range s.form {
								sent[k] = v
							}
						}
						if w := do(s.who, s.target, sent); w.Code != http.StatusSeeOther {
							t.Fatalf("%s: %d", s.target, w.Code)
						}
					}
				}
				take(c.before)
				form := groupFormsOf(t, do("alice", f.page, nil).Body.String(), f.action, f.group)
				take(c.steps)
				for k, v := range f.set {
					form[k] = v
				}
				was := groupFormsKept(t, wk)
				w := do("alice", f.action, form)
				if slices.Contains(c.passes, name) {
					if w.Code != http.StatusSeeOther || groupFormsKept(t, wk) == was {
						t.Errorf("not saved: %d", w.Code)
					}
					return
				}
				if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), groupFormsRefused) {
					t.Errorf("answered %d", w.Code)
				}
				if now := groupFormsKept(t, wk); now != was {
					t.Errorf("changed:\n%s\nfrom:\n%s", now, was)
				}
				// The page is as it is now: its form, saved unchanged, changes nothing.
				if again := groupFormsOf(t, w.Body.String(), f.action, f.group); name != "rename" && name != "remove" {
					if w := do("alice", f.action, again); w.Code != http.StatusSeeOther || groupFormsKept(t, wk) != was {
						t.Errorf("the page's own form: %d, or it had what was refused", w.Code)
					}
				}
			})
		}
	}
}

// Manage… of a group that has gone makes none, whatever id its form has: "no
// id" isn't the id of a group that isn't there.
func TestAFormOfAGroupThatHasGoneMakesNone(t *testing.T) {
	t.Parallel()
	wk, do := groupFormsWiki(t)
	form := groupFormsOf(t, do("alice", "/groups", nil).Body.String(), "/groups/includes", "ops")
	if w := do("ann", "/groups/ops/remove", groupFormsOf(t, do("ann", "/groups", nil).Body.String(), "/groups/ops/remove", "")); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	form.Set("includes", "design")
	was := groupFormsKept(t, wk)
	for _, id := range []string{"", groupFormsBuildID} {
		form.Set("id", id)
		if w := do("alice", "/groups/includes", form); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), groupFormsRefused) || groupFormsKept(t, wk) != was {
			t.Errorf("id %q: %d, or a group was made", id, w.Code)
		}
	}
}

// What changes between a form being let in and its edit is judged
// too, though only the file has it yet: a group made by the name of a new
// one keeps what it includes, a name that ended isn't made again, and a
// user who went isn't either.
func TestAGroupsFormIsJudgedByTheFileItChanges(t *testing.T) {
	t.Parallel()
	broken := func(f *settingsfile.File) { f.SetGroup("product", "includes", "dev, not/one") }
	another := func(f *settingsfile.File) { f.SetGroup("dev", "id", "8899aabbccddeeff") }
	for name, c := range map[string]struct {
		target string
		form   url.Values
		since  func(f *settingsfile.File)
		code   int
		says   string
	}{
		"a group of groups' name taken": {"/groups/includes", url.Values{"new": {"1"}, "group": {"all"}, "includes": {"dev"}},
			func(f *settingsfile.File) { f.SetGroup("all", "includes", "design") }, 400, "There is a group all already."},
		"a group of groups' name, its line in the file broken": {"/groups/includes", url.Values{"new": {"1"}, "group": {"product"}, "includes": {""}},
			broken, 409, "isn't a group's name"},
		"a user's groups, the file broken": {"/admin/users/bob/groups", url.Values{"groups": {"ops"}, "was": {""}},
			broken, 409, "isn't a group's name"},
		"an included group ended": {"/groups/includes", url.Values{"new": {"1"}, "group": {"all"}, "includes": {"ops"}},
			func(f *settingsfile.File) { f.RemoveGroup("ops") }, 400, "There is no group called ops"},
		"the group another": {"/groups/includes", url.Values{"group": {"dev"}, "id": {""}, "was": {""}, "includes": {"ops"}},
			another, 409, groupFormsRefused},
		"the group another, people": {"/groups/dev/people", url.Values{"id": {""}, "was": {"ann"}, "was-owners": {"ann"}, "people": {"bob"}, "owners": {"bob"}},
			another, 409, groupFormsRefused},
		"the group another, renamed": {"/groups/dev/rename", url.Values{"id": {""}, "name": {"crew"}}, another, 409, groupFormsRefused},
		"the group another, removed": {"/groups/dev/remove", url.Values{"id": {""}}, another, 409, groupFormsRefused},
		"a user's new group ended": {"/admin/users/bob/groups", url.Values{"groups": {"ops"}, "was": {""}},
			func(f *settingsfile.File) { f.RemoveGroup("ops") }, 400, "There is no group called ops"},
		"the user in others": {"/admin/users/bob/groups", url.Values{"groups": {"ops"}, "was": {""}},
			func(f *settingsfile.File) { f.Set("bob", "groups", "design") }, 409, groupFormsRefused},
		"the group of others": {"/groups/includes", url.Values{"group": {"product"}, "id": {""}, "was": {"build " + groupFormsBuildID + ", dev -"}, "includes": {"build"}},
			func(f *settingsfile.File) { f.SetGroup("product", "includes", "build") }, 409, groupFormsRefused},
		"a user's form from before an update": {"/admin/users/carl/groups", url.Values{"groups": {""}, "was": {"build"}},
			func(*settingsfile.File) {}, 409, groupFormsRefused},
		"an included group's form from before an update": {"/groups/includes", url.Values{"group": {"product"}, "id": {""}, "was": {"build, dev"}, "includes": {"dev"}},
			func(*settingsfile.File) {}, 409, groupFormsRefused},
		"the user gone": {"/admin/users/bob/groups", url.Values{"groups": {"ops"}, "was": {""}},
			func(f *settingsfile.File) { f.RemoveUser("bob") }, 404, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, _ := groupFormsWiki(t)
			was := ""
			body := &swapBody{r: strings.NewReader(c.form.Encode()), swap: func() {
				f, err := people.ReadConfigFile(wk.Store.StatePath("config"))
				if err != nil {
					t.Error(err)
					return
				}
				c.since(f)
				wikitest.Rewrite(t, wk.Store.StatePath("config"), f.Text())
				was = groupFormsKept(t, wk)
			}}
			w := formBodyPost(web(wk).NewHandler(), gateSession(t, wk, "alice"), c.target, body, true)
			if w.Code != c.code || !strings.Contains(html.UnescapeString(w.Body.String()), c.says) {
				t.Errorf("answered %d, want %d and %q", w.Code, c.code, c.says)
			}
			if now := groupFormsKept(t, wk); was == "" || now != was {
				t.Errorf("changed:\n%s\nfrom:\n%s", now, was)
			}
		})
	}
}

// An admin's Remove leaves the name nowhere whoever gets it later would
// inherit from, a group's owners and a space's list among them, also where
// the user's own section had an error; with one anywhere else in the file
// nobody is removed, and it stays as it is.
func TestARemovedUserLeavesTheirNameNowhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ after, line, says string }{
		"a whole file":              {},
		"an error in their section": {after: "[user bob]\n", line: "role = boss\n"},
		"in another user's":         {"[user carl]\n", "role = boss\n", "boss"},
		"in a group's":              {"[group product]\n", "owners = not/one\n", "not/one"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, do := groupFormsWiki(t)
			for path, edit := range map[string][2]string{
				wk.Store.StatePath("config"):         {c.after, c.after + c.line},
				wk.Store.StatePath("spaces", "team"): {"@dev:writes", "@dev:writes, bob:writes, @design:writes"},
			} {
				b, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(b), edit[0]) {
					t.Fatalf("%s: %v\n%s", path, err, b)
				}
				wikitest.Rewrite(t, path, strings.Replace(string(b), edit[0], edit[1], 1))
			}
			was := groupFormsKept(t, wk)
			w := do("alice", "/admin/users/bob/remove", url.Values{})
			now := groupFormsKept(t, wk)
			if c.says != "" {
				if w.Code != http.StatusConflict || !strings.Contains(html.UnescapeString(w.Body.String()), c.says) || now != was {
					t.Errorf("answered %d, want 409 naming %q; the files:\n%s", w.Code, c.says, now)
				}
				return
			}
			// A password's salt and hash are random, and may spell a name.
			named := regexp.MustCompile(`(?m)^password = .*`).ReplaceAllString(now, "")
			if w.Code != http.StatusSeeOther || strings.Contains(named, "bob") || strings.Contains(named, "design") {
				t.Errorf("answered %d; the files:\n%s", w.Code, now)
			}
			for _, kept := range []string{"[user carl]\n", "[group ops]\nowners = ann\n", "alice:owns, @dev:writes\n"} {
				if !strings.Contains(now, kept) {
					t.Errorf("%q went too:\n%s", kept, now)
				}
			}
		})
	}
}

// Who doesn't manage a group is answered alike whatever id they send, right,
// wrong or none, and as for a group there isn't; and no page of theirs has
// the id, though they are in the group. The Users tab, an admin's, has it.
func TestAGroupsIDIsSaidToWhoManagesItAlone(t *testing.T) {
	t.Parallel()
	wk, do := groupFormsWiki(t)
	was := groupFormsKept(t, wk)
	for action, fields := range map[string]url.Values{
		"/people": {"people": {"carl"}, "owners": {"carl"}, "was": {"carl"}, "was-owners": {"ann"}},
		"/rename": {"name": {"mine"}},
		"/remove": {},
	} {
		for _, group := range []string{"build", "nosuch"} {
			for _, id := range []string{groupFormsBuildID, "8899aabbccddeeff", ""} {
				fields.Set("id", id)
				if w := do("carl", "/groups/"+group+action, fields); w.Code != http.StatusNotFound || w.Body.String() != "404 page not found\n" {
					t.Errorf("carl's %s of %s by the id %q: %d %.80s", action, group, id, w.Code, w.Body)
				}
			}
		}
	}
	if groupFormsKept(t, wk) != was {
		t.Error("carl changed the settings")
	}
	for who, want := range map[string]bool{"alice": true, "ann": true, "carl": false, "bob": false} {
		if got := strings.Contains(do(who, "/groups", nil).Body.String(), groupFormsBuildID); got != want {
			t.Errorf("%s's Groups page has build's id: %v", who, got)
		}
		if got := strings.Contains(do(who, "/admin/users", nil).Body.String(), groupFormsBuildID); got != (who == "alice") {
			t.Errorf("%s's Users tab has build's id: %v", who, got)
		}
	}
	if !slices.Contains(access.KnownGroups(wk.Store.Settings()), "build") {
		t.Error("build is gone")
	}
}
