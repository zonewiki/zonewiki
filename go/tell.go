// Telling someone about a page (Telling someone about a page in
// docs/spec/navigation.md): Tell… in a page's menu, or the tool tell, lets
// who reads a page tell other users who read it, or a group of theirs, that
// they want them to see it, with a line of their own. Nothing is written
// into the page and nothing is committed: it is noted in each one's watch
// file as a mention that was told (pageMention.Told), so it shows, is read
// and is mailed as a mention on a page does (mentions.go).
package main

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
)

// tellNoteMost: how long the line told with a page may be, in characters.
const tellNoteMost = 500

// tellGroup: a group a page can be told to, and who of it reads the page.
type tellGroup struct {
	Name string
	Who  []string
}

// tellables: who user can tell about the page slug: the users who read it
// and can be told (mentionableOn), not user, and the groups user is in
// with someone of those in them. Nothing for a page user doesn't see, in a
// wiki without users, for a visitor.
func (wk *Wiki) tellables(user asker, slug string) (names []string, groups []tellGroup) {
	names = wk.mentionableOn(user, slug, false)
	if len(names) == 0 {
		return nil, nil
	}
	s := wk.settings()
	for _, g := range wk.groupsFor(user) {
		var who []string
		for _, name := range names {
			if s.memberOf(name, g) {
				who = append(who, name)
			}
		}
		if len(who) > 0 {
			groups = append(groups, tellGroup{g, who})
		}
	}
	return names, groups
}

// tellNote: the line told with a page as it is kept: on one line, without
// the spaces around it, at most tellNoteMost characters.
func tellNote(note string) string {
	note = strings.Join(strings.Fields(note), " ")
	if r := []rune(note); len(r) > tellNoteMost {
		note = strings.TrimSpace(string(r[:tellNoteMost])) + "…"
	}
	return note
}

// tellPage: by tells the users names and the members of the groups groups
// about the page slug, with note: each who reads it (tellables) is told
// once, on Updates and by mail for who turned that on. told: who was told,
// A–Z. A name or group by can't tell about this page refuses all of it,
// saying which.
func (wk *Wiki) tellPage(by asker, slug string, names, groups []string, note string) (told []string, err error) {
	canNames, canGroups := wk.tellables(by, slug)
	if len(canNames) == 0 {
		return nil, errors.New("There is nobody else who reads this page to tell.")
	}
	var unknown []string
	add := func(name string) {
		if !slices.Contains(told, name) {
			told = append(told, name)
		}
	}
	for _, name := range names {
		name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "@"))
		if slices.Contains(canNames, name) {
			add(name)
		} else if name != "" && name != by.Name {
			unknown = append(unknown, name)
		}
	}
	for _, g := range groups {
		g = strings.TrimPrefix(strings.TrimSpace(g), "@")
		i := slices.IndexFunc(canGroups, func(t tellGroup) bool { return t.Name == g })
		if i < 0 {
			unknown = append(unknown, "the group "+g)
			continue
		}
		for _, name := range canGroups[i].Who {
			add(name)
		}
	}
	if len(unknown) > 0 {
		return nil, errors.New("Not told: " + strings.Join(unknown, ", ") +
			" can't be told about this page (only who reads it can, and only a group you are in).")
	}
	if len(told) == 0 {
		return nil, errors.New("Nobody was named to tell.")
	}
	slices.Sort(told)
	note = tellNote(note)
	s := wk.settings()
	for _, name := range told {
		wk.changeWatches(name, func(w *watched) bool {
			if w.Mentions == nil {
				w.Mentions = map[string]pageMention{}
			}
			w.Mentions[slug] = pageMention{At: wk.now().Unix(), By: by.Name, Told: true, Note: note}
			return true
		})
		if wk.mails(s, name, "mentioned") {
			wk.tellMail(s, name, by.Name, slug, note)
		}
	}
	return told, nil
}

// tellMail: the mail that by wants name to see the page slug, sent in the
// background; a failure is logged.
func (wk *Wiki) tellMail(s *Settings, name, by, slug, note string) {
	title, _ := wk.shownTitle(slug)
	if title == "" {
		title = mdtext.SlugDisplayName(slug)
	}
	var b strings.Builder
	b.WriteString(by + " wants you to see this page on " + appName + ":\n\n  " + oneLine(title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + pathURL("page", slug) + "\n")
	}
	if note != "" {
		b.WriteString("\n" + by + " wrote: " + note + "\n")
	}
	b.WriteString(mailFooter(s, "when someone mentions you or wants you to see a page"))
	to, subject, body := s.Users[name].Email, by+" wants you to see: "+oneLine(title), b.String()
	go func(wk *Wiki) {
		if err := wk.sendMail(wk.cfg.Mail, to, subject, body); err != nil {
			logf("mail to %s about the page %s: %v", name, slug, err)
		}
	}(wk)
}

// tellRoute: POST /tell/{slug...}: who asks tells the users (user) and
// groups (group) about the page, with a line (note), and is sent back to
// the page, which says who was told (told) or why nobody was (tell_error).
// A page they don't see, or one that isn't there, is not found; in sharing
// mode nobody is told.
func (wk *Wiki) tellRoute(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	slug := r.PathValue("slug")
	if p := wk.safePath(slug); p == "" || !exists(p) || rq.sharing || !wk.mayWatch(rq.who()) || !wk.canSee(rq.who(), slug) || r.ParseForm() != nil {
		http.NotFound(w, r)
		return
	}
	q := url.Values{}
	told, err := wk.tellPage(rq.who(), slug, formNames(r.PostForm["user"]), formNames(r.PostForm["group"]), r.PostFormValue("note"))
	if err != nil {
		q.Set("tell_error", err.Error())
	} else {
		q.Set("told", strings.Join(told, ","))
	}
	http.Redirect(w, r, pathURL("page", slug)+"?"+q.Encode(), http.StatusSeeOther)
}

// formNames: the names a form's fields hold, each field one or several
// separated by commas or spaces (a name field's pills send "anna, bo").
func formNames(values []string) []string {
	var out []string
	for _, v := range values {
		out = append(out, strings.Fields(strings.ReplaceAll(v, ",", " "))...)
	}
	return out
}

// tellTool: the MCP tool tell: the user tells others about a page. A tool
// that writes, though nothing of the wiki (toolWritesOwn): a connection
// that only reads tells nobody either.
func (wk *Wiki) tellTool(args jsonObj, base string, user asker) (string, error) {
	if !wk.mayWatch(user) {
		return "", toolErr("This wiki has no users: there is nobody to tell.")
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	names, err := listArg(args, "to", "to must be a list of user names", splitComma)
	if err != nil {
		return "", err
	}
	groups, err := listArg(args, "groups", "groups must be a list of group names", splitComma)
	if err != nil {
		return "", err
	}
	note, err := strArg(args, "note", false)
	if err != nil {
		return "", err
	}
	slug := wk.mcpPageSlug(strings.TrimSpace(raw), user)
	if slug == "" {
		return "", toolErr("No page " + strconv.Quote(raw) + ". Use list_pages to find its slug.")
	}
	told, err := wk.tellPage(user, slug, names, groups, note)
	if err != nil {
		return "", toolErr(err.Error())
	}
	return "Told " + strings.Join(told, ", ") + " that the user wants them to see " + base + pathURL("page", slug) +
		": on their Updates, and by mail for who turned that on. Nothing was written into the page.", nil
}
