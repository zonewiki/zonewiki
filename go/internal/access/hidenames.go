// What a commit's message says to its reader: the paths and the lists they
// don't see taken out of it (HideCommitNames), and of where its text is
// from (HideSourceNames). Nothing here decides who sees what: it asks as
// any door does (Sees, SeesTasksAt, CanSeeInHistory) and changes the text.
// Which list a text names is namedlists.go's, whose lists there are
// spacelists.go's, which words of it are a store's package place's.

package access

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// HideCommitNames: the message of the commit v (its store's, as the caller
// has it) for user, the paths in it user may not see as "a private page"
// ("a group's page", "a task's file"): a commit that
// moved a page out of a private folder, or rewrote links in one, is in the
// shared page's history too. hidden: the names of the commit's files user
// may not see (CanSeeInHistory: a message is the history's),
// as git gives them, which are taken out whole
// whatever they hold (a space, a comma, a parenthesis), and with them the
// folders such a file is in, inside its place, as a message writes a
// folder, with its "/" ("Move ~/alice/home/how to quit/ to notes/x/" reads
// "Move a private page to notes/x/": a folder reads as a page does, and
// tells no more) or, in a commit made by hand, without it, each in
// whatever case the message has it (ReplaceName); then any other word of a
// store user may not see there (hideStoreWords), with the rest of its
// line, as a name may hold anything (place.NameLineEnd).
//
// To who isn't in the main space, the main space's paths among hidden
// are taken out as well, with the folders they are in.
//
// Nor does it name a list, or a space, to who doesn't see where the
// commit wrote (listChangeHidden): a commit about a list of a space, or a
// private one, that writes something others see too (a list moved to the
// space, renamed in the pages that show it, deleted into a shared list)
// is in their history; to them it says only that a list changed. That is
// told by the commit's files and the registries as the commit has them
// (without a commit any such file hides it), as the names the lists have
// today may have changed since (a list
// renamed, deleted, its name given to another); and by those names too
// (spaceListNames: the main space's and those of every made space with a
// folder; one with no file is no one's), for a message read without the
// commit's files. A private space's list is hidden by the files alone.
//
// seen: the commit's files user sees, whose names and folders are read
// whole (ownFiles); without them more is hidden, never less. Not asked
// for a commit made by hand that its reader reads as written
// (pages.AsWritten).
func (ac *Access) HideCommitNames(user Asker, v storage.VersionAt, msg string, hidden []string, seen ...string) string {
	if ac.listChangeHidden(user, v, msg, hidden) {
		return MsgListChangedHidden.With().String()
	}
	if ac.NamesListUnseen(user, msg) {
		return MsgListChangedHidden.With().String()
	}
	main := place.Everyone()
	inMain := ac.Sees(main, user)
	if !place.NamesKeptDir(msg) && inMain {
		return msg
	}
	msg = replaceNames(msg, ac.hiddenNames(user, hidden, inMain))
	return ac.hideStoreWords(user, msg, place.OwnWords(msg, ac.ownFiles(user, seen))...)
}

// listChangeHidden: the commit sha of msg, which wrote the files hidden
// that user doesn't see, is about a list (mayNameList) kept where
// user doesn't see the tasks (HideCommitNames): the place of one of those
// files, a space they
// aren't in, someone else's private place or the main space they aren't
// in, had a list msg names in its registry when the commit was made or
// just before (a list moved there or renamed there; one deleted from
// there). Told by the registries as the commit has them, as the names the
// lists have today may have changed since (a list renamed, deleted, its
// name given to another). Not when msg is the one Zonewiki writes for that
// list moved or made shared into a place user sees, whose registry the
// commit wrote with it (SaysListCameTo): a list moved out of a space into
// the main space is theirs to read about. Without a commit ("") any such
// file hides it. The commit v is read in its store, as the caller has it,
// never guessed from its files; a store that can't say hides it. A message about a list names it with "#"; one that names
// a space without (a group renamed) has the space's paths taken out
// instead (HideCommitNames).
func (ac *Access) listChangeHidden(user Asker, v storage.VersionAt, msg string, hidden []string) bool {
	if !mayNameList(msg) {
		return false
	}
	unseen := ac.unseenTaskOwners(user, hidden)
	if len(unseen) == 0 {
		return false
	}
	if v.ID == "" {
		return true
	}
	ctx := context.Background()
	h, err := ac.HistoryIn(v.Store)
	var c storage.Change
	if err == nil {
		c, err = h.Change(ctx, v.ID)
	}
	if err != nil {
		return true // the history couldn't say which: hidden, as without a commit
	}
	named, ok := ac.listsNamedAt(ctx, h, c, msg, unseen) // the lists msg names that were kept where user doesn't see
	if !ok {
		return true
	}
	if len(named) == 0 {
		return false
	}
	return !ac.listCameToSeen(ctx, h, user, c, msg, named)
}

// unseenTaskOwners: the owners of the places of the files hidden whose
// tasks user doesn't see.
func (ac *Access) unseenTaskOwners(user Asker, hidden []string) []Owner {
	var unseen []Owner
	for _, f := range hidden {
		p := ac.HistoryPlaceOf(f)
		if owner, ok := p.TasksOwner(); ok && !slices.Contains(unseen, owner) && !ac.SeesTasksAt(user, p) {
			unseen = append(unseen, owner)
		}
	}
	return unseen
}

// listsNamedAt: the lists msg names that were in the registry of one of
// the owners unseen when the version c was made or just before, in its
// first parent (ok false when one of those registries couldn't be read).
func (ac *Access) listsNamedAt(ctx context.Context, h storage.History, c storage.Change, msg string, unseen []Owner) ([]string, bool) {
	// A first version has no before.
	ats := []storage.Version{c.ID}
	if len(c.Parents) > 0 {
		ats = append(ats, c.Parents[0])
	}
	var named []string
	for _, owner := range unseen {
		for _, at := range ats {
			names, ok := ac.registryAt(ctx, h, at, owner)
			if !ok {
				return nil, false
			}
			for _, l := range names {
				if NamesList(msg, l) && !slices.Contains(named, l) {
					named = append(named, l)
				}
			}
		}
	}
	return named, true
}

// listCameToSeen: msg is how Zonewiki says one of the lists named came to
// a place user sees, by its registry the version c wrote: any other
// message (a revert quoting a move into a space, an assistant's summary)
// may say more than the list's name. A merge wrote none (as git's log
// without -m listed none of its files): its message, a remote's, says
// nothing came. In a store per space the reading below finds nothing for a
// merge either, as no store holds a registry user sees beside one they
// don't; a store that keeps every space's registry (KeptWhole:
// SQLite) can, so the check stays. It only hides more, never less.
func (ac *Access) listCameToSeen(ctx context.Context, h storage.History, user Asker, c storage.Change, msg string, named []string) bool {
	if len(c.Parents) > 1 {
		return false
	}
	for _, f := range store.FilesOf(c) {
		p := ac.HistoryPlaceOf(f.Path)
		if owner, ok := p.TasksOwner(); ok && ac.SeesTasksAt(user, p) {
			if rel, _ := ac.WikiRel(ac.TaskFiles.ListsPath(owner)); rel == f.Path {
				for _, l := range named {
					if !SaysListCameTo(msg, l, owner) {
						continue
					}
					// A registry that couldn't be read says nothing came to user.
					if names, _ := ac.registryAt(ctx, h, c.ID, owner); slices.Contains(names, l) {
						return true
					}
				}
			}
		}
	}
	return false
}

// SaysListCameTo: msg is, whole, the message Zonewiki writes for the list
// name moved to owner's place (SetListPlaceOp) or made shared there
// (ShareListOp), a message that names nothing but the list and that place.
func SaysListCameTo(msg, name string, owner Owner) bool {
	if msg == commitwords.ListMovedTo.Words(name, tasksyntax.PlaceWords(owner).String()) {
		return true
	}
	if g, ok := owner.Group(); ok {
		return msg == commitwords.ListSharedWith.Words(name, g)
	}
	return owner.Shared() && msg == commitwords.ListShared.Words(name)
}

// registryAt: the names of the lists in owner's registry as the version
// at has it (none where it has none: TextAt's ErrNotExist). ok false: the
// history couldn't say (any other error: a failed read, a damaged blob),
// or the registry doesn't parse; never read as "no lists there".
func (ac *Access) registryAt(ctx context.Context, h storage.History, at storage.Version, owner Owner) ([]string, bool) {
	rel, inWiki := ac.WikiRel(ac.TaskFiles.ListsPath(owner))
	if !inWiki {
		return nil, false
	}
	raw, err := h.TextAt(ctx, at, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	reg, ok := taskfiles.ParseRegistry([]byte(raw))
	if !ok || reg == nil {
		return nil, false
	}
	var names []string
	for _, l := range reg.Lists {
		names = append(names, l.Name)
	}
	return names, true
}

// NamesListUnseen: msg names a list of a space user sees none of, or
// may, when the spaces' lists can't be told (spaceListNames).
func (ac *Access) NamesListUnseen(user Asker, msg string) bool {
	return ac.namesListUnseen(user, msg, false)
}

// namesListUnseen: NamesListUnseen of msg; cut: it may have been cut off
// at its end, in a list's name (namedIn).
func (ac *Access) namesListUnseen(user Asker, msg string, cut bool) bool {
	if !mayNameList(msg) {
		return false
	}
	lists, ok := ac.spaceListNames()
	if !ok {
		return true // spaces/ or a registry couldn't be read: hidden, as when git can't say
	}
	// A name of lists in several places (each place's general) is
	// hidden only from who sees none of them: the commit may be about
	// the reader's.
	texts := listTexts(msg)
	for name, owners := range lists {
		if namedIn(texts, name, cut) && !slices.ContainsFunc(owners, func(o Owner) bool { return ac.SeesTasksAt(user, ac.OwnerPlace(o)) }) {
			return true
		}
	}
	return false
}

// hiddenNames: the names of the files hidden from user, and the folders
// that name them, each with what stands for it (inMain: user is in the
// main space).
func (ac *Access) hiddenNames(user Asker, hidden []string, inMain bool) map[string]string {
	names := map[string]string{} // a name to hide, and what stands for it
	for _, f := range hidden {
		if p := ac.HistoryPlaceOf(f); p.Shared() && !ac.isTaskFile(f) {
			if inMain {
				continue
			}
			// A path of the main space to who isn't in it: whole, and
			// every folder it is in, with its "/" as Zonewiki writes one.
			as := place.HiddenAs(f)
			names[f], names[strings.TrimSuffix(f, ".md")] = as, as
			for i := strings.IndexByte(f, '/'); i >= 0; i = nextSlash(f, i) {
				names[f[:i+1]] = as
			}
			continue
		}
		as := place.HiddenAs(f)
		names[f], names[strings.TrimSuffix(f, ".md")] = as, as
		// The folders of a file kept in a user's or a group's folder, where
		// user doesn't see that place (hidden may hold more than that: what
		// a list of the watched pages doesn't list, and a file no one is
		// shown, a dot file, in a place of the reader's own).
		if !ac.isMainTaskFile(f) && !ac.Sees(ac.HistoryPlaceOf(f), user) {
			for _, folder := range place.FoldersWithin(f) {
				// With its "/", as Zonewiki writes a folder, and without,
				// as someone's own commit may ("moved ~/alice/home/a b
				// into notes").
				names[folder], names[strings.TrimSuffix(folder, "/")] = as, as
			}
		}
	}
	return names
}

// nextSlash: the place of the next "/" in s after the one at i, -1 for
// none.
func nextSlash(s string, i int) int {
	if j := strings.IndexByte(s[i+1:], '/'); j >= 0 {
		return i + 1 + j
	}
	return -1
}

// replaceNames: msg with each of names replaced by what stands for it,
// and nothing after it: at the doors the names are files their reader
// sees, which only a list leaves out (CommitSaid tells a commit with a
// file its reader doesn't see in Zonewiki's words). A caller with names
// its reader may not know would leave the rest of a longer one that
// starts with one of them ("Plan (x)" after "Plan").
func replaceNames(msg string, names map[string]string) string {
	// Longest first, so that a name that starts another doesn't take part of it.
	for _, name := range slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	}) {
		msg = ReplaceName(msg, name, names[name])
	}
	return msg
}

// ReplaceName: msg with name, where it stands as a whole (no letter, digit,
// ".", "-", "_" or "/" just before or after it), as as. In whatever case
// the message writes it: PlaceOf takes Private/Alice/a for alice's as
// well, and someone's own commit may write it so. (But for the few letters
// whose small form takes another number of bytes, İ or ẞ: those are found
// as they are written, sameLength.)
func ReplaceName(msg, name, as string) string {
	if name == "" {
		return msg
	}
	// The same places in in as in msg: what is found in the one is cut
	// from the other.
	in, find := sameLength(msg), sameLength(name)
	if len(in) != len(msg) || len(find) != len(name) { // not UTF-8: as it is written
		in, find = msg, name
	}
	var out strings.Builder
	for {
		i := strings.Index(in, find)
		if i < 0 {
			break
		}
		before, _ := utf8.DecodeLastRuneInString(msg[:i])
		after, _ := utf8.DecodeRuneInString(msg[i+len(name):])
		if (i == 0 || !place.PathRune(before)) && (i+len(name) == len(msg) || !place.PathRune(after)) {
			out.WriteString(msg[:i] + as)
		} else {
			out.WriteString(msg[:i+len(name)])
		}
		msg, in = msg[i+len(name):], in[i+len(name):]
	}
	return out.String() + msg
}

// sameLength: s in small letters, each letter in its place: one whose
// small form takes another number of bytes stays as it is, so that a
// place in the result is the same place in s.
func sameLength(s string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, s)
}

// HideSourceNames: the Source trailer of a commit (where an
// assistant said its text is from, history.CommitMark) as user may read
// it, at every door that shows it (CommitSaid): each store's word in it
// hidden as in a message (hideStoreWords: a URL's own words of no store
// hide nothing, "https://host/dev/plan" still names dev), and all of it
// where it names a list of a space user doesn't see, as a message is
// hidden (NamesListUnseen), or ends in the start of such a name where a
// source's length cut it off (history.SourceMax). seen: the commit's files
// user sees, read whole as in its message (HideCommitNames, ownFiles).
func (ac *Access) HideSourceNames(user Asker, source string, seen ...string) string {
	if ac.namesListUnseen(user, source, utf8.RuneCountInString(source) >= history.SourceMax) {
		return place.HiddenAs(source)
	}
	return ac.hideStoreWords(user, source, place.OwnWords(source, ac.ownFiles(user, seen))...)
}

// hideStoreWords: a commit's msg with each name user may not see
// replaced, with the words it goes on in. Each word of msg that is a
// store's rel (StoreWords, read by spelling alone) is shown only where
// seesStoreWord says so, and a user's folder named alone only to who sees
// it (userFolderWords); any other is replaced, with the rest of its line,
// as hiddenAs says of it, and so is a shown word that overlaps a hidden
// one ("main/dev/plan" holds "dev/plan"), the overlapping words replaced
// as one (hiddenSpans). But a hidden word of no store wholly inside a
// shown word, or starting in a URL whose addresses of the wiki the reader
// all sees (urlWords), hides nothing (withoutNoStoreInsideShown). Where
// the stores can't be told (HistoryKeys names none but "", as of a git
// wiki whose store couldn't be opened), no URL is told apart: every word
// of no store hides. On a store that keeps every space (KeptWhole:
// SQLite, its one store "") the stores are told: each word of a URL is
// judged by the place it names (seesStoreWord), a URL of no place of the
// wiki read as written, and a word of a space or user the settings have is
// a store's. own: words of msg known to be user's to see, one of another
// store inside it hidden to its own end alone
// (place.OwnWords).
func (ac *Access) hideStoreWords(user Asker, msg string, own ...place.JudgedWord) string {
	stores, known := map[storage.StoreKey]bool{}, ac.KeptWhole()
	for _, k := range ac.HistoryKeys() {
		stores[k], known = true, known || k != ""
	}
	kept := ac.storeOrSpace(stores)
	var urls []place.URLSpan
	if known {
		urls = place.URLSpans(msg)
	}
	found, words := place.StoreWords(msg), append(ac.userFolderWords(user, msg), ac.urlWords(user, msg, urls, stores, kept)...)
	if len(found) == 0 && len(words) == 0 {
		return msg
	}
	for _, w := range found {
		words = append(words, place.JudgedWord{Word: w, Hidden: !ac.seesStoreWord(user, w, stores)})
	}
	words = append(words, own...)
	slices.SortStableFunc(words, func(a, b place.JudgedWord) int { return a.Word.At - b.Word.At })
	isStore := func(key string) bool { return stores[storage.StoreKey(key)] }
	if stores[""] { // one store keeps every space: a store per space there would be
		isStore = func(key string) bool {
			name, _, _ := strings.Cut(strings.TrimPrefix(key, place.UserMark+"/"), "/")
			_, known := ac.userFolderPlace(name)
			return kept(key) || known && key == place.UserFolder(name)
		}
	}
	return place.HideJudged(msg, words, isStore, urls)
}

// ownFiles: of the commit's files user sees (seen), those that lie in a
// place they see (asked here again): what its message may name as its own
// (place.OwnWords). No task's file, each judged by its task.
func (ac *Access) ownFiles(user Asker, seen []string) []string {
	var out []string
	for _, f := range seen {
		if !ac.isTaskFile(f) && ac.Sees(ac.HistoryPlaceOf(f), user) {
			out = append(out, f)
		}
	}
	return out
}

// userFolderWords: the users' folders msg names alone (userFoldersIn),
// each shown only where the settings have the user and user sees their
// place; its store none.
func (ac *Access) userFolderWords(user Asker, msg string) []place.JudgedWord {
	var out []place.JudgedWord
	for _, f := range ac.userFoldersIn(msg) {
		out = append(out, place.JudgedWord{Word: f.word, Hidden: !f.known || !ac.Sees(f.of, user), Placed: true})
	}
	return out
}

// urlWords: a word over each URL of msg (urls) that holds an address of
// the wiki user doesn't see (place.URLAddressHidden), hidden, named as
// the first such address is: a store's key or a space the settings have
// ("dev", "ops" with no store: kept, storeOrSpace's) asked as its home (seesStoreWord), a
// user's folder shown only where the settings have the user and user
// sees their place. So "uploads/~alice/…", "uploads/dev/…", "spaces/…",
// "%7E/alice", "/~alice" and "(https://h/dev)" are judged as the store or
// user they name; the words of a page in it are judged as anywhere too.
// The main space with no store yet (its folder not written) is shown to
// who reads main, any other space without one to no one.
func (ac *Access) urlWords(user Asker, msg string, urls []place.URLSpan, stores map[storage.StoreKey]bool, kept func(key string) bool) []place.JudgedWord {
	seesKey := func(key string) bool {
		if key == place.MainSpaceName && !stores[storage.StoreKey(key)] {
			return ac.Sees(place.Everyone(), user) // main with no store yet: its readers, as its pages
		}
		return ac.seesStoreWord(user, place.StoreWord{Store: key, Rel: key}, stores)
	}
	j := place.AddressJudge{Kept: kept, Sees: seesKey,
		SeesUser: func(name string) bool { of, known := ac.userFolderPlace(name); return known && ac.Sees(of, user) }}
	var out []place.JudgedWord
	for _, u := range urls {
		if rel, hidden := place.URLAddressHidden(msg[u.From:u.To], j); hidden {
			out = append(out, place.JudgedWord{Word: place.StoreWord{Word: msg[u.From:u.To], At: u.From, Rel: rel}, Hidden: true, Placed: true})
		}
	}
	return out
}

// storeOrSpace: whether a key is a store's (stores), a place the settings
// name (people's Names: the main space, a made space's or a user's
// private one, "~/alice/journal", its store listed or not) or a made
// space's whose file is gone, its folder still there (UnlistedSpaces,
// asked once for the message; every key where they can't be told): a word
// seesStoreWord judges, as outside a URL ("ops/plan" with no store hidden
// from everyone).
func (ac *Access) storeOrSpace(stores map[storage.StoreKey]bool) func(key string) bool {
	unlisted := sync.OnceValues(ac.UnlistedSpaces)
	return func(key string) bool {
		if stores[storage.StoreKey(key)] || ac.Settings().Names(key) {
			return true
		}
		names, err := unlisted()
		return err != nil || slices.Contains(names, key)
	}
}

// seesStoreWord: user may be shown the word w of a commit's message: its
// store is one of the wiki's now (stores), user reads its
// place now (Sees, the main space's too: a visitor and a narrowed
// connection are asked), and sees the file it names in the history
// (CanSeeInHistory). A store's key alone ("dev/") is asked as its home.
// Every failed step hides it: a store that isn't there, a rel of no
// one's place, one that isn't clean. On a wiki kept whole on a space's
// paths (SQLite's: stores holds "", which no store per space has) every
// word's store is "", its place judged as anywhere.
func (ac *Access) seesStoreWord(user Asker, w place.StoreWord, stores map[storage.StoreKey]bool) bool {
	key := storage.StoreKey(w.Store)
	if stores[""] {
		key = ""
	}
	if !stores[key] {
		return false
	}
	rel := w.Rel
	if rel == w.Store {
		rel = place.IndexOf(w.Store)
	}
	return ac.Sees(ac.PlaceOf(rel), user) && ac.CanSeeInHistory(user, strings.TrimSuffix(rel, ".md"))
}
