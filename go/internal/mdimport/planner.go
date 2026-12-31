// What every source of an import shares (Importing pages in
// docs/spec/editor.md): the run that makes a Plan from a source's pages,
// each page's and folder's slug part and its clashes, the names linked
// files get in the uploads, the report's lists and the index page.

package mdimport

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"zonewiki/internal/mdtext"
)

// ErrNoNotes: the folder holds no markdown note to import.
var ErrNoNotes = errors.New("the folder has no markdown notes (.md files)")

// NoLinkError: Options.Link wrote no link to the page Slug, one of the
// notes': Convert fails with it, so no page holds a link to nothing.
type NoLinkError struct{ Slug string }

func (e *NoLinkError) Error() string { return "mdimport: no link to " + e.Slug }

// note: a page of the folder (a markdown file, a DokuWiki page) and the
// page it becomes.
type note struct {
	src    string // its path in the folder
	slug   string // the page's full slug, under Options.Folder
	title  string // its title in the source, a link's label when it has none
	listed string // how the index page lists it
	raw    string // its text as read
}

// source: one kind of folder an import reads. read finds its pages and
// files (and reports what it leaves out); text converts one page, run
// twice by plan (planner.collect first); top is the page whose text
// heads the folder's index page, nil for none.
type source interface {
	read() ([]*note, []string, error)
	text(n *note) string
	kind() Source
	top() *note
}

// planner: one Convert's state shared by every source. plan runs a
// source's pages through it twice: first to learn which files they link
// to (collect), so each gets its name in the order of the folder's
// paths, then to write the pages.
type planner struct {
	o       Options
	linked  map[string]bool   // collect: the files a page links to
	names   map[string]string // a file's path → its name in the uploads ("" for none)
	collect bool
	report  map[*[]string]map[string]bool
	rep     Report
	noLink  string // the first slug Options.Link wrote no link to: Convert fails
}

// Convert reads the folder fsys and plans it as pages under o.Folder,
// following the rules in Importing pages in docs/spec/editor.md: a
// DokuWiki when it holds one's pages/ and no notes (dokuRoot), else
// markdown notes. It writes nothing; the error is fsys's, ErrNoNotes or
// a *NoLinkError.
func Convert(fsys fs.FS, o Options) (*Plan, error) {
	if o.Folder == "" {
		return nil, errors.New("mdimport: no folder to import into")
	}
	if o.Link == nil {
		return nil, errors.New("mdimport: no way to write a link")
	}
	if o.PagePart == nil {
		o.PagePart = func(string) bool { return true }
	}
	if o.FileName == nil {
		o.FileName = func(want string) (string, error) { return want, nil }
	}
	if o.FileURL == nil {
		o.FileURL = url.PathEscape
	}
	p := &planner{o: o, linked: map[string]bool{}, names: map[string]string{}, report: map[*[]string]map[string]bool{}}
	base, doku, err := dokuRoot(fsys)
	if err != nil {
		return nil, err
	}
	if doku {
		return p.plan(newDokuWiki(fsys, base, p))
	}
	return p.plan(newMarkdown(fsys, p))
}

// plan: the Plan of s's pages and the files they link to.
func (p *planner) plan(s source) (*Plan, error) {
	notes, files, err := s.read()
	if err != nil {
		return nil, err
	}
	top := s.top()
	if len(notes) == 0 && top == nil {
		return nil, ErrNoNotes
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].src < notes[j].src })
	sort.Strings(files)
	// Each page is converted twice, which counts as one: half of it in
	// each run.
	step := func(half int) error {
		if p.o.Progress == nil {
			return nil
		}
		return p.o.Progress(half/2, len(notes))
	}
	p.collect = true
	for i, n := range notes {
		if err := step(i); err != nil {
			return nil, err
		}
		s.text(n)
	}
	head := ""
	if top != nil {
		s.text(top)
	}
	p.collect = false
	plan := &Plan{}
	if err := p.nameFiles(files, s.kind(), plan); err != nil {
		return nil, err
	}
	for i, n := range notes {
		if err := step(len(notes) + i); err != nil {
			return nil, err
		}
		plan.Pages = append(plan.Pages, Page{Slug: n.slug, Text: s.text(n)})
	}
	if top != nil {
		head = s.text(top)
	}
	for _, list := range []*[]string{&p.rep.Renamed, &p.rep.Ambiguous, &p.rep.Missing, &p.rep.Lost, &p.rep.LeftOut} {
		sort.Strings(*list)
	}
	p.rep.Source = s.kind()
	plan.Report = p.rep
	plan.Index = Page{Slug: p.o.Folder + "/index", Text: p.indexText(s.kind(), notes, head)}
	if p.noLink != "" {
		return nil, &NoLinkError{p.noLink}
	}
	return plan, nil
}

// nameFiles: the files a page links to get their names in the uploads,
// in the order of their paths (files sorted), and go into plan; the
// others are reported as left out.
func (p *planner) nameFiles(files []string, kind Source, plan *Plan) error {
	linker := "note"
	if kind == DokuWiki {
		linker = "page"
	}
	for _, f := range files {
		if !p.linked[f] {
			p.add(&p.rep.LeftOut, fmt.Sprintf("%s: no %s links to it", code(f), linker))
			continue
		}
		name, err := p.o.FileName(path.Base(f))
		if err != nil {
			return err
		}
		p.names[f] = name
		if name == "" {
			p.add(&p.rep.LeftOut, fmt.Sprintf("%s: no name a file in the wiki can have", code(f)))
		} else {
			plan.Files = append(plan.Files, File{Src: f, Name: name})
		}
	}
	return nil
}

// add puts a line in a list of the report once (not while collecting).
func (p *planner) add(list *[]string, line string) {
	if p.collect {
		return
	}
	if p.report[list] == nil {
		p.report[list] = map[string]bool{}
	}
	if !p.report[list][line] {
		p.report[list][line] = true
		*list = append(*list, line)
	}
}

// code: s as a markdown code span, whatever backticks it holds: its fence
// is one longer than the longest run of them in s, and padded when s
// starts or ends with one. Report lines are markdown.
func code(s string) string {
	longest, run := 0, 0
	for _, c := range s {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if longest > 0 {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

func joinSlug(dir, part string) string {
	if dir == "" {
		return part
	}
	return dir + "/" + part
}

// part: a file's or folder's name as a part of a slug, and why it isn't
// the name slugified ("" when it is). Notes and folders each have their
// own names in a folder (a page and a folder may share one); space is the
// key of those taken. A name holding a "/" (a DokuWiki's
// percent-encoded "%2F") is refused as one part, never two.
func (p *planner) part(name, space string, taken map[string]bool) (string, string) {
	parted := strings.Contains(name, "/")
	s := strings.TrimLeft(mdtext.ToSlug(norm.NFC.String(strings.ReplaceAll(name, "/", "-"))), "_-")
	why := ""
	if s == "" {
		s, why = "note", "no letter a page's name keeps"
	}
	if parted || !p.o.PagePart(s) {
		s, why = s+"-", "not a name a page may have"
	} else if p.o.NoteRefused != nil && strings.HasPrefix(space, "n\x00") {
		if r := p.o.NoteRefused(s); r != "" {
			s, why = s+"-", r
		}
	}
	if taken[space+s] {
		why = "another has the name"
		if space == "n\x00\x00" && s == "index" {
			why = "the folder's index page has the name"
		}
		base := s
		for i := 2; taken[space+s]; i++ {
			s = base + "-" + strconv.Itoa(i)
		}
	}
	taken[space+s] = true
	return s, why
}

// fileURL: the URL a link to the folder's file src takes, false when the
// file has no name in the uploads.
func (p *planner) fileURL(src string) (string, bool) {
	if p.collect {
		p.linked[src] = true
		return "", true
	}
	name := p.names[src]
	if name == "" {
		return "", false
	}
	return p.o.FileURL(name), true
}

// indexName: the index page's title, the folder's name.
func (p *planner) indexName() string {
	if p.o.Name != "" {
		return p.o.Name
	}
	return mdtext.SlugDisplayName(p.o.Folder)
}

// linkTo: a wikilink to the page of the full slug, at the anchor after
// it ("#section", "" for none), with the label (mdtext.PageWikilink), its
// page part written by Options.Link; where Link writes none, the slug is
// kept (noLink) and the plan fails, so no page holds a link to nothing.
func (p *planner) linkTo(slug, at, label string) string {
	page, ok := p.o.Link(slug)
	if !ok && p.noLink == "" {
		p.noLink = slug
	}
	return mdtext.PageWikilink(page+at, label)
}

// anchor: a wikilink's "#section" for the section, "" for none.
func anchor(section string) string {
	if section == "" {
		return ""
	}
	return "#" + section
}

// indexText: the folder's index page: a title, or head (the source's own
// start page, which has one), what was imported (kind), a list of every
// page imported, the report.
func (p *planner) indexText(kind Source, notes []*note, head string) string {
	var b strings.Builder
	if head == "" {
		head = "# " + p.indexName() + "\n"
	}
	b.WriteString(strings.TrimRight(head, "\r\n") + "\n\n")
	pages := "pages"
	if len(notes) == 1 {
		pages = "page"
	}
	fmt.Fprintf(&b, "Imported from %s: %d %s.\n\n## Pages\n\n", kind.Phrase(), len(notes), pages)
	for _, n := range notes {
		b.WriteString("- " + p.linkTo(n.slug, "", n.listed) + "\n")
	}
	for _, sec := range []struct {
		title string
		lines []string
	}{
		{"Renamed", p.rep.Renamed},
		{"Links with several targets", p.rep.Ambiguous},
		{"Links to nothing", p.rep.Missing},
		{"Lost on the way", p.rep.Lost},
		{"Left out", p.rep.LeftOut},
	} {
		if len(sec.lines) == 0 {
			continue
		}
		b.WriteString("\n## " + sec.title + "\n\n")
		for _, l := range sec.lines {
			b.WriteString("- " + l + "\n")
		}
	}
	return b.String()
}
