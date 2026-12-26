// Zonewiki's own documentation, for the MCP tool zone_help: the manual
// (docs/manual/*.md, for users), the README and the spec (docs/spec/*.md,
// for whoever builds Zonewiki), searched by section with BM25, so an assistant
// answers questions about Zonewiki itself (how to rename a task list's tabs, a
// setting, the query syntax) from the docs rather than from guesses. The
// manual's passages come first: they say it in a user's words. Which pages
// the manual has, in reading order (ManualPages), is here too: /help shows
// the same (help.go).

package shared

import (
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"zonewiki/internal/render"
	"zonewiki/internal/semantic"
	"zonewiki/internal/textsearch"
)

// DocsDir holds README.md and docs/spec/ (the --docs flag); "" finds them
// next to the browser code's folder (public/) in a checkout, else takes the
// binary's copy (DocsRoot in files.go).
// Open to the doors, as the start and help's command set it.
//
//zone:door
var DocsDir string

// How Zonewiki is tested: nothing a user asks about.
var manualSkip = map[string]bool{"testing": true}

// manualChunkChars: a search hit's size. Long sections are split at
// paragraphs into pieces of at most this, so a hit is the passage, not a
// whole long section.
const manualChunkChars = 1500

// HelpDoc is one document of the help: a page of the manual, the manual's
// contents (README.md, name ""), a spec file, or the spec's list.
// Open to the doors as a type they are handed.
//
//zone:door
type HelpDoc struct {
	Name string // "", "tasks", "spec", "spec/tasks"
	Path string // the file; "" for the spec's list, which is made
}

// HelpNameRE: a name a page of the manual or the spec may have: lowercase
// letters, digits and hyphens. A file in docs/manual or docs/spec with any
// other name is left out of them.
// Open to the doors for Help, as a name's form.
//
//zone:door
var HelpNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ManualPages: the manual's pages in reading order: the contents
// (README.md) first, then the pages in the order its links name them, then
// any it doesn't link, by name.
// Open to the doors for Help: Zonewiki's own docs, no page.
//
//zone:door
func ManualPages() []HelpDoc {
	root := DocsRoot()
	if root == nil {
		return nil
	}
	dir := "docs/manual"
	readme := path.Join(dir, "README.md")
	if !fsExists(root, readme) {
		return nil
	}
	out := []HelpDoc{{"", readme}}
	seen := map[string]bool{}
	text, _ := ReadDoc(readme)
	for _, m := range manualLinkRE.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if p := path.Join(dir, name+".md"); !seen[name] && fsExists(root, p) {
			seen[name] = true
			out = append(out, HelpDoc{name, p})
		}
	}
	paths, _ := fs.Glob(root, path.Join(dir, "*.md"))
	sort.Strings(paths)
	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".md")
		if name != "README" && !seen[name] && HelpNameRE.MatchString(name) {
			out = append(out, HelpDoc{name, p})
		}
	}
	return out
}

var manualLinkRE = regexp.MustCompile(`\]\(([a-z0-9][a-z0-9-]*)\.md(?:#[^)]*)?\)`)

type manualTopic struct{ Name, Path string }

// ManualTopics: the docs by topic name: the manual ("manual", its
// contents, then "manual/tasks" … in reading order), "readme", then each
// spec file's name ("tasks", "editor", …), in that order.
// Open to the doors for Help: Zonewiki's own docs, no page.
//
//zone:door
func ManualTopics() []manualTopic {
	root := DocsRoot()
	if root == nil {
		return nil
	}
	var found []manualTopic
	for _, d := range ManualPages() {
		name := "manual"
		if d.Name != "" {
			name += "/" + d.Name
		}
		found = append(found, manualTopic{name, d.Path})
	}
	if fsExists(root, "README.md") {
		found = append(found, manualTopic{"readme", "README.md"})
	}
	paths, _ := fs.Glob(root, "docs/spec/*.md")
	sort.Strings(paths)
	for _, p := range paths {
		if name := strings.TrimSuffix(filepath.Base(p), ".md"); !manualSkip[name] {
			found = append(found, manualTopic{name, p})
		}
	}
	return found
}

type docHeading struct {
	Level int
	Text  string
}

// ManualHeadings: a doc's headings.
func (sh *Shared) ManualHeadings(text string) []docHeading {
	var out []docHeading
	for _, h := range render.PageHeadings(text) {
		out = append(out, docHeading{h.Level, h.Text})
	}
	return out
}

// ManualTitle: a doc's first heading ("Tasks"), else the topic name.
func (sh *Shared) ManualTitle(topic, text string) string {
	if h := sh.ManualHeadings(text); len(h) > 0 {
		return h[0].Text
	}
	return topic
}

// manualDoc is a passage of the docs.
type manualDoc struct{ Topic, Title, Heading, Text string }

var manualIndex struct {
	mu   sync.Mutex
	key  string
	docs []manualDoc
	ix   *textsearch.Index
}

// ManualFind: the passages most relevant to the query, best first. The
// BM25 index over every doc's sections is rebuilt when a doc file changes.
func (sh *Shared) ManualFind(query string, limit int) []manualDoc {
	topics, root := ManualTopics(), DocsRoot()
	var key strings.Builder
	for _, t := range topics {
		if st, err := fs.Stat(root, t.Path); err == nil {
			key.WriteString(t.Path + "\x00" + st.ModTime().String() + "\x00")
		}
	}
	manualIndex.mu.Lock()
	defer manualIndex.mu.Unlock()
	if manualIndex.ix == nil || manualIndex.key != key.String() {
		var docs []manualDoc
		var tokens [][]string
		for _, t := range topics {
			text, err := ReadDoc(t.Path)
			if err != nil {
				continue
			}
			title := sh.ManualTitle(t.Name, text)
			for _, s := range semantic.ChunkSections(text, manualChunkChars) {
				docs = append(docs, manualDoc{t.Name, title, s.Heading, s.Body})
				tokens = append(tokens, append(textsearch.Tokenize(s.Heading+"\n"+s.Body),
					textsearch.RepeatTokens(t.Name+" "+title+" "+s.Heading, textsearch.TitleWeight)...))
			}
		}
		manualIndex.key, manualIndex.docs, manualIndex.ix = key.String(), docs, textsearch.NewIndex(tokens)
	}
	// The manual's best passages first, in the first half of the places
	// (rounded up), then the rest's (README, spec), each filling what the
	// other leaves: a user's question gets the manual's answer first and
	// the spec's details after it. Their scores aren't compared: a spec
	// section that lists files scores high on any word it names.
	isManual := func(doc int) bool { return isManualTopic(manualIndex.docs[doc].Topic) }
	manual := manualIndex.ix.SearchWhere(query, limit, isManual)
	rest := manualIndex.ix.SearchWhere(query, limit, func(doc int) bool { return !isManual(doc) })
	n := min(len(manual), max((limit+1)/2, limit-len(rest)))
	var out []manualDoc
	for _, h := range append(manual[:n], rest...) {
		if len(out) == limit {
			break
		}
		out = append(out, manualIndex.docs[h.Doc])
	}
	return out
}

func isManualTopic(topic string) bool {
	return topic == "manual" || strings.HasPrefix(topic, "manual/")
}
