// The report of zonewiki space adopt (design-8 section 5 and 4.6): what
// the admin is told before the members read anything. First who reads
// what: every commit, author, committer and version of the branch
// becomes the members'; then the paths the space would keep but never
// show (judged by the store's own name rules, Access.SpaceStoreRules),
// and the pages whose "/"-led links now name a space first. Each count is made or the
// stage stops: a count that couldn't be made is never 0.

package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/adopt"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// adoptNamed: how many paths or pages the report names of a count; the
// summary says how many more there are.
const adoptNamed = 20

// AdoptReport: the dry run's facts and counts, which the summary says
// first and --json writes beside its other fields (adoptSummary embeds
// it, exported so that a summary read back fills it). A further count (the
// @zone authors an --own-authors would vouch for, the branches and tags
// a fetch of all heads would carry) is one more field and one more line
// of facts.
type AdoptReport struct {
	Commits       int      `json:"commits"`        // of the branch's history, Zonewiki's commit not counted
	People        int      `json:"people"`         // authors and committers, each name and address as written
	Files         int      `json:"files"`          // in the branch's head
	Pages         int      `json:"pages"`          // of those, the space's pages
	Gone          int      `json:"gone"`           // files once in the history and not in its head
	Unshown       int      `json:"unshown"`        // the head's files the space's store never shows
	UnshownPaths  []string `json:"unshown_paths"`  // the first adoptNamed of them
	LinksAbsolute int      `json:"links_absolute"` // "/"-led links in the pages
	LinkPages     int      `json:"link_pages"`     // pages holding one
	LinkPagesSaid []string `json:"link_pages_named"`

	readers string // who reads it all, in words (adoptReaders)
}

// adoptReportOf: the report of the staged repository repo, checked out,
// whose head lists head (ListHead's), its paths judged by rules (the
// space's store's, Below its key): the history read through the store
// (StagedRepo.History), the pages' texts through an os.Root of the
// checkout, so that no link in it is followed out. An error where any
// count can't be made.
func adoptReportOf(repo store.StagedRepo, head []store.TreeEntry, rules storage.NameRules, readers string) (AdoptReport, error) {
	h, err := repo.History()
	if err != nil {
		return AdoptReport{}, err
	}
	root, err := os.OpenRoot(repo.Dir)
	if err != nil {
		return AdoptReport{}, err
	}
	defer root.Close()
	rep := AdoptReport{Commits: h.Commits, People: h.People, UnshownPaths: []string{}, LinkPagesSaid: []string{}, readers: readers}
	inHead := map[string]bool{}
	for _, e := range head {
		inHead[e.Path] = true
		if err := rep.count(root, rules, e); err != nil {
			return AdoptReport{}, err
		}
	}
	for p := range h.Paths {
		if !inHead[p] {
			rep.Gone++
		}
	}
	slices.Sort(rep.UnshownPaths)
	slices.Sort(rep.LinkPagesSaid)
	rep.UnshownPaths = rep.UnshownPaths[:min(len(rep.UnshownPaths), adoptNamed)]
	rep.LinkPagesSaid = rep.LinkPagesSaid[:min(len(rep.LinkPagesSaid), adoptNamed)]
	return rep, nil
}

// count: the head's entry e added to the report's counts: a file, shown
// or not as the store's rules say (a page, or a file they take, as the
// store's landing judges one); a page's "/"-led links, its text read
// from root.
func (rep *AdoptReport) count(root *os.Root, rules storage.NameRules, e store.TreeEntry) error {
	rep.Files++
	page := storage.KindOf(rules, e.Path) == storage.KindPage
	if !page && !rules.FileOK(e.Path) {
		rep.Unshown++
		rep.UnshownPaths = append(rep.UnshownPaths, e.Path)
		return nil
	}
	if !page {
		return nil
	}
	rep.Pages++
	text, err := root.ReadFile(e.Path)
	if err != nil {
		return fmt.Errorf("the page %s of the checkout can't be read for its links: %w", e.Path, err)
	}
	if n := pages.LinksFromTop(string(text)); n > 0 {
		rep.LinksAbsolute += n
		rep.LinkPages++
		rep.LinkPagesSaid = append(rep.LinkPagesSaid, strings.TrimSuffix(e.Path, ".md"))
	}
	return nil
}

// facts: the report's lines, in the order the summary says them: who
// reads every version first.
func (rep AdoptReport) facts() []string {
	lines := []string{
		fmt.Sprintf("every version becomes the members': %s will read the branch's whole history, %s by %s (authors and committers, each one's name and e-mail address), "+
			"every version of %s (the %d in its head and %d once there and now gone), through page history, Changes, deleted pages and search",
			rep.readers, history.Counted(rep.Commits, "commit", "commits"), history.Counted(rep.People, "person", "people"),
			history.Counted(rep.Files+rep.Gone, "file", "files"), rep.Files, rep.Gone),
		fmt.Sprintf("pages among the files: %d", rep.Pages),
	}
	if rep.Unshown > 0 {
		lines = append(lines, fmt.Sprintf("files kept in the space's folder and history but shown by Zonewiki nowhere: %d: %s", rep.Unshown, adoptNames(rep.UnshownPaths, rep.Unshown)))
	}
	if rep.LinksAbsolute > 0 {
		lines = append(lines, fmt.Sprintf("links led by / (which names a space first, no longer this folder's top): %d in %s: %s",
			rep.LinksAbsolute, history.Counted(rep.LinkPages, "page", "pages"), adoptNames(rep.LinkPagesSaid, rep.LinkPages)))
	}
	return lines
}

// adoptNames: names, the first of all of them, as a list, with how many
// more there are.
func adoptNames(names []string, all int) string {
	said := strings.Join(names, ", ")
	if more := all - len(names); more > 0 {
		said += fmt.Sprintf(" and %d more", more)
	}
	return said
}

// adoptReaders: who reads the adopted space, in words: a private or
// personal space's user alone, by name; a made space's entries as given, or,
// with none, whoever its member list takes in once it has entries.
func (r *adoptRun) adoptReaders() string {
	if r.kind != adopt.KindMade {
		if owner, ok := place.SpaceStores.FolderOwner(r.key); ok {
			if user, ok := owner.User(); ok {
				return "its user " + user + " alone"
			}
		}
		return fmt.Sprintf("its user (%s) alone", r.key) // KeyKind took the key, so not reached
	}
	if len(r.entries) == 0 {
		return "whoever the space's member list takes in (it has no entries yet)"
	}
	said := make([]string, len(r.entries))
	for i, e := range r.entries {
		said[i] = e.String()
	}
	return "everyone the space's entries take in (" + strings.Join(said, ", ") + ")"
}
