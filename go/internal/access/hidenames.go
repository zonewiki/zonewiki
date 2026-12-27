// What a commit's message says to its reader: the paths they don't see
// taken out of it (HideCommitNames), and of where its text is from
// (HideSourceNames). A list's name reads as written.
// Nothing here decides who sees what: it asks as
// any door does (Sees, SeesTasksAt, CanSeeInHistory) and changes the text.
// Which words of it are a store's is package place's.

package access

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// HideCommitNames: a commit's message msg for user, the paths in it user
// may not see as "a private page"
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
// seen: the commit's files user sees, whose names and folders are read
// whole (ownFiles); without them more is hidden, never less. Not asked
// for a commit made by hand that its reader reads as written
// (pages.AsWritten).
func (ac *Access) HideCommitNames(user Asker, msg string, hidden []string, seen ...string) string {
	main := place.Everyone()
	inMain := ac.Sees(main, user)
	if !place.NamesKeptDir(msg) && inMain {
		return msg
	}
	msg = replaceNames(msg, ac.hiddenNames(user, hidden, inMain))
	return ac.hideStoreWords(user, msg, place.OwnWords(msg, ac.ownFiles(user, seen))...)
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
// hide nothing, "https://host/dev/plan" still names dev). seen: the commit's files
// user sees, read whole as in its message (HideCommitNames, ownFiles).
func (ac *Access) HideSourceNames(user Asker, source string, seen ...string) string {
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
