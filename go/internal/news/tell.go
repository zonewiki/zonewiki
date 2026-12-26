// Telling someone about a page (Telling someone about a page in
// docs/spec/navigation.md): Tell… in a page's menu, or the tool tell, lets
// who reads a page tell other users who read it, or a group of theirs, that
// they want them to see it, with a line of their own. Nothing is written
// into the page and nothing is committed: it is noted in each one's watch
// file as a mention that was told (PageMention.Told), so it shows, is read
// and is mailed as a mention on a page does (mentions.go).

package news

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// tellNoteMost: how long the line told with a page may be, in characters.
const tellNoteMost = 500

// TellGroup: a space a page can be told to (one the teller is in, by its
// name), and who of its people reads the page.
// Open to the doors as a type they show.
//
//zone:door
type TellGroup struct {
	Name string
	Who  []string
}

// Tellables: who user can tell about the page slug: the users who read it
// and can be told (MentionableOn), not user, and the spaces user is in
// with someone of those in them, each with those of its people (by its
// member list: SeersAmong, the names A–Z as MentionableOn gives them).
// Nothing for a page user doesn't see, for an asker of no name, for a
// visitor. Who is named is of one set of settings, that user is asked under
// (SettingsUnder); the spaces are listed by those in effect (SpacesFor), so
// a change meanwhile may leave one out, never add a name.
func (nw *News) Tellables(user access.Asker, slug string) (names []string, groups []TellGroup) {
	s := nw.SettingsUnder(user)
	user.Under = s
	names = nw.MentionableOn(user, slug, false)
	if len(names) == 0 {
		return nil, nil
	}
	for _, g := range nw.SpacesFor(user) {
		p, _ := nw.PlaceAt(place.SpaceFolder(g))
		if who := nw.SeersAmong(s, p, names); len(who) > 0 {
			groups = append(groups, TellGroup{g, who})
		}
	}
	return names, groups
}

// TellNote: the line told with a page as it is kept: on one line, without
// the spaces around it, at most tellNoteMost characters.
// Open to the doors for a transfer, which writes a note as a tell does.
//
//zone:door
func TellNote(note string) string {
	note = strings.Join(strings.Fields(note), " ")
	if r := []rune(note); len(r) > tellNoteMost {
		note = strings.TrimSpace(string(r[:tellNoteMost])) + "…"
	}
	return note
}

// Why TellPage told nobody: nobody else reads the page, nobody was named,
// or a name or group named can't be told (TellRefusedError).
var (
	// ErrTellNobodyElse: a page told of that only the teller reads. Open to
	// the doors, which tell it apart.
	//
	//zone:door
	ErrTellNobodyElse = errors.New("There is nobody else who reads this page to tell.")
	// ErrTellNoneNamed: a page told of to no one. Open to the doors, which
	// tell it apart.
	//
	//zone:door
	ErrTellNoneNamed = errors.New("Nobody was named to tell.")
)

// TellRefusedError: the names and groups ("the group dev") TellPage was
// given that can't be told about the page.
// Open to the doors, which tell it apart.
//
//zone:door
type TellRefusedError struct{ Names []string }

func (e *TellRefusedError) Error() string {
	return "Not told: " + strings.Join(e.Names, ", ") +
		" can't be told about this page (only who reads it can, and only a group you are in)."
}

// TellPage: by tells the users names and the members of the groups groups
// about the page slug, with note: each who reads it (tellables) is told
// once, on Updates and by mail for who turned that on. told: who was told,
// A–Z; untold: who couldn't be, their watch file unreadable (no mail
// either). A name or group by can't tell about this page refuses all of it,
// saying which.
//
//zone:complex 16
func (nw *News) TellPage(by access.Asker, slug string, names, groups []string, note string) (told, untold []string, err error) {
	canNames, canGroups := nw.Tellables(by, slug)
	if len(canNames) == 0 {
		return nil, nil, ErrTellNobodyElse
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
		i := slices.IndexFunc(canGroups, func(t TellGroup) bool { return t.Name == g })
		if i < 0 {
			unknown = append(unknown, "the group "+g)
			continue
		}
		for _, name := range canGroups[i].Who {
			add(name)
		}
	}
	if len(unknown) > 0 {
		return nil, nil, &TellRefusedError{unknown}
	}
	if len(told) == 0 {
		return nil, nil, ErrTellNoneNamed
	}
	slices.Sort(told)
	note = TellNote(note)
	s := nw.Settings()
	for _, name := range told {
		if !nw.ChangeWatches(name, func(w *shared.Watched) bool {
			if w.Mentions == nil {
				w.Mentions = map[string]shared.PageMention{}
			}
			w.Mentions[slug] = shared.PageMention{At: nw.Now().Unix(), By: by.Name, Told: true, Note: note}
			return true
		}) {
			untold = append(untold, name)
		} else if nw.Mails(s, name, "mentioned") {
			nw.tellMail(s, name, by.Name, slug, note)
		}
	}
	return slices.DeleteFunc(told, func(n string) bool { return slices.Contains(untold, n) }), untold, nil
}

// tellMail: the mail that by wants name to see the page slug, sent in the
// background; a failure is logged.
func (nw *News) tellMail(s *people.Settings, name, by, slug, note string) {
	title, _ := nw.shownTitle(slug)
	if title == "" {
		title = mdtext.SlugDisplayName(slug)
	}
	var b strings.Builder
	b.WriteString(by + " wants you to see this page on " + store.AppName + ":\n\n  " + store.OneLine(title) + "\n")
	if s.BaseURL != "" {
		b.WriteString("  " + s.BaseURL + mdtext.PathURL("page", slug) + "\n")
	}
	if note != "" {
		b.WriteString("\n" + by + " wrote: " + note + "\n")
	}
	b.WriteString(MailFooter(s, "when someone mentions you or wants you to see a page"))
	to, subject, body := s.Users[name].Email, by+" wants you to see: "+store.OneLine(title), b.String()
	go func() {
		if err := nw.SendMail(nw.Cfg.Mail, to, subject, body); err != nil {
			oplog.Logf("mail to %s about the page %s: %v", name, slug, err)
		}
	}()
}
