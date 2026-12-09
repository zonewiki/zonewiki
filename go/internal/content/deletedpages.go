// Deleted Pages (Deleted Pages in docs/spec/navigation.md): the pages the
// history holds that aren't on disk, newest deletion first, each with the
// commit that took it away, its title and its last version, and who may
// read one of them (ReadsDeleted).

package content

import (
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// DeletedPage is a page in git history but not on disk.
type DeletedPage struct {
	Slug, Title, Sha, Date string
	parent                 string // the commit before the deletion, which has the page's last text
	// to: the page the commit Sha renamed it to ("" for a delete): a move
	// to another place is a delete in the place it left, a rename inside
	// one place none (movedOut), and hides no older delete of the name.
	to string
}

// movedOut: the page p went away from its place: deleted, or renamed into
// another place, as the history reads the two names (HistoryPlaceOf: a
// page of private/<user>/ that became spaces/~/<user>/ stayed with its
// user); judged as it is asked, so a change of the users counts at once.
func (cn *Content) movedOut(p DeletedPage) bool {
	return p.to == "" || cn.HistoryPlaceOf(p.Slug) != cn.HistoryPlaceOf(p.to)
}

// ListDeletedPages: the deleted pages (not on disk now), newest deletion
// first; a page moved to another place is deleted in the one it left
// (movedOut).
func (cn *Content) ListDeletedPages() []DeletedPage {
	if !cn.Cfg.GitEnabled {
		return nil
	}
	head := strings.TrimSpace(cn.RunGit("rev-parse", "--verify", "-q", "HEAD").Stdout)
	if head == "" {
		return nil
	}
	cn.deletions.Lock()
	defer cn.deletions.Unlock()
	if cn.deletions.wiki != cn.Cfg.Data {
		cn.deletions.wiki, cn.deletions.head, cn.deletions.pages, cn.deletions.titles = cn.Cfg.Data, "", nil, nil
	}
	if head != cn.deletions.head {
		since := head
		if cn.deletions.head != "" && cn.RunGit("merge-base", "--is-ancestor", cn.deletions.head, head).Code == 0 {
			since = cn.deletions.head + ".." + head
		}
		newer, ok := cn.readDeletions(since)
		if !ok {
			return nil
		}
		if since == head { // the first look, or a history that was rewritten
			cn.deletions.pages = nil
		}
		// A name deleted in what is new has nothing older to keep; one only
		// renamed there keeps its older events behind the new.
		taken := map[string]bool{}
		for _, p := range newer {
			taken[p.Slug] = taken[p.Slug] || p.to == ""
		}
		cn.deletions.pages = append(newer, slices.DeleteFunc(cn.deletions.pages, func(p DeletedPage) bool { return taken[p.Slug] })...)
		cn.deletions.head = head
	}
	existing := cn.SlugSet()
	var out []DeletedPage
	listed := map[string]bool{}
	for _, p := range cn.deletions.pages {
		// A name's newest event that took a page out of its place: a rename
		// inside it hides nothing older than itself.
		if !existing[p.Slug] && !listed[p.Slug] && cn.movedOut(p) {
			listed[p.Slug] = true
			out = append(out, p)
		}
	}
	cn.addDeletedTitles(out)
	return out
}

// readDeletions: the pages deleted or renamed in the commits of revs
// (git log's range, renames found as git finds them), newest first, each
// slug's renames down to its latest deletion and that deletion, with the
// commit before each (DeletedPage.parent: its tree has the last text) and,
// for a rename, the name it went to (DeletedPage.to): whether a rename
// left the page's place is asked as the list is (movedOut), which lists a
// slug's newest event that did. The same walk of the history as deletions
// alone took: git finds the renames to tell them from deletions either way.
func (cn *Content) readDeletions(revs string) ([]DeletedPage, bool) {
	r := cn.RunGit("log", "-M", "--diff-filter=DR", "--format=%x1e%H\t%P\t%as", "--name-status", "-z", revs)
	if r.Code != 0 {
		return nil, false
	}
	deleted := map[string]bool{}
	var out []DeletedPage
	for _, record := range history.LogRecords(r.Stdout) {
		sha, parent, date := deletionCommit(record.Head)
		if parent == "" {
			continue
		}
		// -z --name-status: a status, then its path, or a rename's two.
		for f := record.Fields; len(f) >= 2; {
			name, to := f[1], ""
			if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
				to, f = f[2], f[3:]
			} else {
				f = f[2:]
			}
			if !strings.HasSuffix(name, ".md") || strings.HasPrefix(name, ".") {
				continue
			}
			slug := strings.TrimSuffix(name, ".md")
			if deleted[slug] || !deletedPageName(slug) {
				continue
			}
			deleted[slug] = to == ""
			out = append(out, DeletedPage{Slug: slug, Sha: sha, Date: date, parent: parent, to: strings.TrimSuffix(to, ".md")})
		}
	}
	return out, true
}

// deletedPageName: slug, a deleted file's path without .md, names a page
// as the wiki's walk finds pages (WalkPages): every part of it a page's,
// no folder of it hidden or beginning with "_" (an upload's folder, a
// task's files' at the top and in every space), a user's mark only where
// it may be. Anything else git holds as .md is no page Deleted Pages lists
// or brings back.
func deletedPageName(slug string) bool {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		if !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return false
		}
	}
	return place.UserMarkPlaced(slug)
}

// addDeletedTitles gives each page its title as its last version has it
// (DeletedTitle), those not known yet asked of git in one call; under
// deletions' lock.
func (cn *Content) addDeletedTitles(pages []DeletedPage) {
	if cn.deletions.titles == nil {
		cn.deletions.titles = map[string]string{}
	}
	var ask []string
	for _, p := range pages {
		// A name with a line break can't be asked in a batch (a line a name).
		if _, ok := cn.deletions.titles[p.parent+":"+p.Slug]; !ok && !strings.ContainsAny(p.Slug, "\n\r") {
			ask = append(ask, p.parent+":"+p.Slug+".md")
		}
	}
	if len(ask) > 0 {
		// cat-file --batch: "<sha> blob <size>\n<content>\n" an object, "<name> missing\n" for none.
		out := cn.RunGitIn(history.GitTimeout, strings.Join(ask, "\n")+"\n", "cat-file", "--batch").Stdout
		for _, name := range ask {
			key := strings.TrimSuffix(name, ".md")
			line, rest, _ := strings.Cut(out, "\n")
			f := strings.Fields(line)
			size, err := 0, error(nil)
			if len(f) == 3 && f[1] == "blob" {
				size, err = strconv.Atoi(f[2])
			}
			if len(f) != 3 || f[1] != "blob" || err != nil || size > len(rest) {
				cn.deletions.titles[key] = ""
				out = rest
				continue
			}
			_, slug, _ := strings.Cut(key, ":")
			cn.deletions.titles[key] = mdtext.PageTitle(rest[:size], slug)
			out = strings.TrimPrefix(rest[size:], "\n")
		}
	}
	for i := range pages {
		if t := cn.deletions.titles[pages[i].parent+":"+pages[i].Slug]; t != "" {
			pages[i].Title = t
		} else {
			pages[i].Title = mdtext.SlugDisplayName(pages[i].Slug)
		}
	}
}

// deletionCommit: a commit as "%H\t%P\t%as" reads: its sha, its first
// parent ("" for none) and its day.
func deletionCommit(line string) (sha, parent, date string) {
	parts := strings.SplitN(line, "\t", 3)
	if len(parts) > 1 {
		if ps := strings.Fields(parts[1]); len(ps) > 0 {
			parent = ps[0]
		}
	}
	if len(parts) > 2 {
		date = parts[2]
	}
	return parts[0], parent, date
}

// LastDeletion: what Deleted Pages lists for the page slug: the newest
// commit that took a page of that name out of its place (sha: deleted it,
// or moved it to another place; a rename inside one is passed by,
// movedOut), the commit before it (which has its last text) and the day;
// ok false when git has none, for a name of no page (deletedPageName),
// and for user where the history doesn't give them that last text
// (CanSeeInHistoryAt), as for a name that never had a page. A log of the
// one file sees every rename away as a deletion: each is asked what it
// renamed the file to, newest first, until one left the place.
func (cn *Content) LastDeletion(user access.Asker, slug string) (sha, parent, date string, ok bool) {
	rel := slug + ".md"
	if !cn.Cfg.GitEnabled || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !cn.CanSeeInHistory(user, rel) {
		return "", "", "", false
	}
	r := cn.RunGit("--literal-pathspecs", "log", "--format=%H\t%P\t%as", "--diff-filter=D", "--", rel)
	if r.Code != 0 {
		return "", "", "", false
	}
	for _, line := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		if sha, parent, date = deletionCommit(line); parent != "" && cn.movedOut(DeletedPage{Slug: slug, to: cn.wentTo(rel, sha)}) {
			return sha, parent, date, cn.CanSeeInHistoryAt(user, rel, parent)
		}
	}
	return "", "", "", false
}

// DeletedVersion: the page slug that the commit sha took out of its
// place (deleted it, or moved it to another place: movedOut, as Deleted
// Pages has it), as it was last: its last version before sha (the newest
// commit before sha that changed its file) and that version's text. The
// file at that name, read at the name, so a version of that place alone;
// whatever the page's history (PageLog) follows to under another name.
// Only a version user may read in the history (CanSeeInHistoryAt), as
// PageLog gives none other, asked of the path before git is: who writes
// the name now may still not read every version git holds there. ok
// false when sha took no page of that name out of its place, or for a
// version user may not read.
func (cn *Content) DeletedVersion(user access.Asker, slug, sha string) (version, text string, ok bool) {
	rel := slug + ".md"
	if !cn.Cfg.GitEnabled || !history.ShaRE.MatchString(sha) || strings.ContainsAny(rel, "\n\r") || !deletedPageName(slug) || !cn.CanSeeInHistory(user, rel) ||
		cn.RunGit("cat-file", "-e", sha+":"+rel).Code == 0 || cn.RunGit("cat-file", "-e", sha+"^:"+rel).Code != 0 ||
		!cn.movedOut(DeletedPage{Slug: slug, to: cn.wentTo(rel, sha)}) {
		return "", "", false
	}
	r := cn.RunGit("--literal-pathspecs", "log", "-1", "--format=%H", sha+"^", "--", rel)
	if version = strings.TrimSpace(r.Stdout); r.Code != 0 || version == "" || !cn.CanSeeInHistoryAt(user, rel, version) {
		return "", "", false
	}
	show := cn.RunGit("show", version+":"+rel)
	return version, show.Stdout, show.Code == 0
}

// wentTo: the page the file rel went to in the commit sha, as git
// finds renames in it against its first parent (as readDeletions reads
// them): "" when sha deleted it, or didn't take it away.
func (cn *Content) wentTo(rel, sha string) string {
	r := cn.RunGit("diff-tree", "-M", "-r", "--name-status", "-z", sha+"^", sha)
	f := strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00")
	for len(f) >= 2 {
		if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
			if f[1] == rel {
				return strings.TrimSuffix(f[2], ".md")
			}
			f = f[3:]
		} else {
			f = f[2:]
		}
	}
	return ""
}

// DeletedTitle: a deleted page's title as its last version (at parent)
// has it, read only where the history gives user that version
// (CanSeeInHistoryAt); its name's otherwise.
func (cn *Content) DeletedTitle(user access.Asker, parent, slug string) string {
	if cn.CanSeeInHistoryAt(user, slug+".md", parent) {
		if r := cn.RunGit("show", parent+":"+slug+".md"); r.Code == 0 {
			return mdtext.PageTitle(r.Stdout, slug)
		}
	}
	return mdtext.SlugDisplayName(slug)
}

// DeletedPageShown: a deleted page as Deleted Pages shows it to its user,
// Past when only its past is the user's (SeesPast), which offers no
// Restore; NoRestore why Restore would be refused where they read the
// page's place but don't write there (NoRestoreWhy: an ended space).
type DeletedPageShown struct {
	DeletedPage
	Past      bool
	NoRestore string
}

// DeletedPagesFor: the deleted pages (ListDeletedPages) Deleted Pages
// shows rq's user, newest deletion first: those they read as they were
// last (ReadsDeleted) and that sharing mode shows (SeesPast). Every door
// that lists them asks this.
func (cn *Content) DeletedPagesFor(rq *Req) []DeletedPageShown {
	// Sharing mode: a deleted page's tags are gone with it; its folder still
	// counts. One whose past alone is the user's (SeesPast: a page deleted
	// in private/ or groups/, before spaces/) can't come back there.
	var pages []DeletedPageShown
	for _, p := range cn.ListDeletedPages() {
		if shown, past := cn.SeesPast(rq, p.Slug); shown && cn.ReadsDeleted(rq.User, p) {
			pages = append(pages, DeletedPageShown{DeletedPage: p, Past: past, NoRestore: cn.NoRestoreWhy(rq.User, p.Slug)})
		}
	}
	return pages
}

// NoRestoreWhy: why a page at slug, deleted or of an older version, can't
// come back for user, who reads its past there: they don't write in its
// place (Writes), as WriteRefused says (an ended space is restored first,
// who reads a space alone asks its owners); "" where Restore is theirs to
// try (its own refusals say the rest).
func (cn *Content) NoRestoreWhy(user access.Asker, slug string) string {
	if p := cn.PlaceOf(slug); !cn.Writes(p, user) {
		return cn.WriteRefused(user, p).String()
	}
	return ""
}

// ReadsDeleted: user may read the page p of Deleted Pages in the history
// as it was last (CanSeeInHistoryAt of its last version, whose title the
// list shows): the list shows no other.
func (cn *Content) ReadsDeleted(user access.Asker, p DeletedPage) bool {
	return cn.CanSeeInHistoryAt(user, p.Slug+".md", p.parent)
}
