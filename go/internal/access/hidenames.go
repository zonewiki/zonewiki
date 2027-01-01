// What a commit's message says to its reader: the paths they don't see
// taken out of it (HideCommitNames), and of where its text is from
// (HideSourceNames). A list's name reads as written. Nothing here decides
// who sees what: it asks as any door does (Sees, CanSeeInHistory) and
// changes the text. Which words of it are a store's is package place's.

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
// may not see as "a private page" ("a group's page", "a task's file"): a
// commit that moved a page out of a private folder, or rewrote links in
// one, is in the shared page's history too. hidden: the names of the
// commit's files user may not see (CanSeeInHistory: a message is the
// history's), as git gives them, which are taken out whole whatever they
// hold (a space, a comma, a parenthesis), and with them the folders such a
// file is in, inside its place, as a message writes a folder, with its "/"
// ("Move ~/alice/home/how to quit/ to notes/x/" reads "Move a private page
// to notes/x/": a folder reads as a page does, and tells no more) or, in a
// commit made by hand, without it, each in whatever case the message has
// it (ReplaceName); then any other word of a store user may not see there
// (hideStoreWords), with the rest of its line, as a name may hold anything
// (place.NameLineEnd).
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

// HideSourceNames: the Source trailer of a commit (where an assistant said
// its text is from, history.CommitMark) as user may read it, at every door
// that shows it (CommitSaid): each store's word in it hidden as in a
// message (hideStoreWords). seen: the commit's files user sees, read whole
// as in its message (HideCommitNames, ownFiles).
func (ac *Access) HideSourceNames(user Asker, source string, seen ...string) string {
	return ac.hideStoreWords(user, source, place.OwnWords(source, ac.ownFiles(user, seen))...)
}

// hideStoreWords: a commit's msg with each name of a place user may not see
// replaced, with the rest of its line, as HiddenAs says of it: each word of
// msg that may be a store's rel (StoreWords, read by spelling alone) that
// names a place of the wiki (wordJudge), a user's folder alone and a URL
// holding an address (folderWords, urlWords). A shown word that overlaps a
// hidden one goes with it ("main/dev/plan" holds "dev/plan"). A word that
// names no place ("and/or") reads as written; where which places there are
// can't be told every one names one (storeOrSpace). own: words of msg known
// to be user's to see, one of another store inside it hidden to its own end
// alone (place.OwnWords).
func (ac *Access) hideStoreWords(user Asker, msg string, own ...place.JudgedWord) string {
	found, urls := place.StoreWords(msg), place.URLSpans(msg)
	j := ac.wordJudge(user)
	words := append(j.folderWords(msg), j.urlWords(msg, urls)...)
	shown := slices.Clone(own)
	for _, w := range found {
		if j.names(w.Store) {
			shown = append(shown, place.JudgedWord{Word: w})
		}
	}
	for _, w := range found {
		named := j.names(w.Store)
		if place.InURL(urls, w.At) && !(named && j.kept(w.Store)) {
			continue // the URL's to judge (urlWords)
		}
		words = append(words, place.JudgedWord{Word: w, Hidden: named && !j.sees(w) || !named && j.hidesUnnamed(msg, w, shown)})
	}
	words = append(words, own...)
	slices.SortStableFunc(words, func(a, b place.JudgedWord) int { return a.Word.At - b.Word.At })
	return place.HideJudged(msg, words)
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

// wordJudge: what the words of one message are judged by for user: the
// wiki's stores and places as they were when it was made (storeOrSpace).
type wordJudge struct {
	ac     *Access
	user   Asker
	stores map[storage.StoreKey]bool
	names  func(key string) bool // a key is one of the wiki's places
}

// wordJudge: a wordJudge of user's.
func (ac *Access) wordJudge(user Asker) wordJudge {
	stores := map[storage.StoreKey]bool{}
	for _, k := range ac.HistoryKeys() {
		stores[k] = true
	}
	return wordJudge{ac, user, stores, ac.storeOrSpace(stores)}
}

// kept: the place key has its store, or lies in the one that keeps every
// space ("": SQLite's).
func (j wordJudge) kept(key string) bool { return j.stores[storage.StoreKey(key)] || j.stores[""] }

// sees: user may be shown w, a word of a place the wiki has.
func (j wordJudge) sees(w place.StoreWord) bool { return j.ac.seesStoreWord(j.user, w, j.stores) }

// hidesUnnamed: the word w of msg, whose own key names no place, names one
// all the same that user may not see: in another of its readings
// (hidesReading), or, where it lies in none of the words shown, as a space
// of another user's without its mark (bareSpace) or in an address written
// without its scheme, as the text around it to the next spaces is read in
// a URL ("zone.example/dev", "%257E/alice/home/x"). In one of shown it is
// that word read from within ("a/dev" of "main/a/dev").
func (j wordJudge) hidesUnnamed(msg string, w place.StoreWord, shown []place.JudgedWord) bool {
	if slices.ContainsFunc(place.WordReadings(msg, w), j.hidesReading) {
		return true
	}
	end := w.At + len(w.Word)
	if slices.ContainsFunc(shown, func(o place.JudgedWord) bool { return o.Word.At <= w.At && end <= o.Word.At+len(o.Word.Word) }) {
		return false
	}
	if j.bareSpace(w.Rel) {
		return true
	}
	notSpace := func(r rune) bool { return !unicode.IsSpace(r) }
	from := len(strings.TrimRightFunc(msg[:w.At], notSpace))
	to := len(msg) - len(strings.TrimLeftFunc(msg[w.At:], notSpace))
	_, hidden := place.URLAddressHidden(msg[from:to], j.addresses())
	return hidden
}

// bareSpace: rel starts with the name of a user whose place user doesn't
// see and that of a space they have, without the user's mark
// ("alice/journal/x", also what is found of "～/alice/journal/x").
func (j wordJudge) bareSpace(rel string) bool {
	key, _, ok := place.StoreOf(place.UserMark + "/" + rel + "/.")
	name, _, _ := strings.Cut(rel, "/")
	return ok && !j.seesUserFolder(name) && j.names(key)
}

// hidesReading: rel, a path a word may be read as, is one user may not
// see: a user's folder, any path below one that isn't a store's they see
// (whether or not its user or space is there), or one of a place the wiki
// has.
func (j wordJudge) hidesReading(rel string) bool {
	below, private := strings.CutPrefix(rel, place.UserMark+"/")
	if private && !strings.Contains(below, "/") {
		return !j.seesUserFolder(below)
	}
	key, _, ok := place.StoreOf(rel + "/.")
	if !private && (!ok || !j.names(key)) {
		return false
	}
	return !ok || !j.sees(place.StoreWord{Store: key, Rel: rel})
}

// seesUserFolder: user may be shown the folder of the user name, named
// alone in a message or a URL: who sees their place, and anyone where the
// settings have no such user ("~/ghost" names no one's). Without settings
// that isn't known, and it is hidden.
func (j wordJudge) seesUserFolder(name string) bool {
	of, known := j.ac.userFolderPlace(name)
	return !known && j.ac.Settings() != nil || j.ac.Sees(of, j.user)
}

// folderWords: the users' folders msg names alone (place.UserFolderWords),
// each as seesUserFolder says.
func (j wordJudge) folderWords(msg string) []place.JudgedWord {
	var out []place.JudgedWord
	for _, w := range place.UserFolderWords(msg) {
		out = append(out, place.JudgedWord{Word: w, Hidden: !j.seesUserFolder(strings.TrimPrefix(w.Rel, place.UserMark+"/"))})
	}
	return out
}

// addresses: how an address in a URL is judged for user: a place the wiki
// has ("dev", "ops" with no store) as its home, a user's folder as one
// named alone. The main space with no store yet (its folder not written) is
// shown to who reads main, any other space without one to no one.
func (j wordJudge) addresses() place.AddressJudge {
	sees := func(key string) bool {
		if key == place.MainSpaceName && !j.kept(key) {
			return j.ac.Sees(place.Everyone(), j.user)
		}
		return j.sees(place.StoreWord{Store: key, Rel: key})
	}
	return place.AddressJudge{Kept: j.names, Sees: sees, SeesUser: j.seesUserFolder}
}

// urlWords: a word over each URL of msg (urls) that holds an address of the
// wiki user doesn't see (place.URLAddressHidden), hidden, named as the
// first such address is. So "uploads/~alice/…", "uploads/dev/…",
// "spaces/…", "%7E/alice", "/~alice" and "(https://h/dev)" are judged as
// the store or user they name; the words of a place in it are judged as
// anywhere too.
func (j wordJudge) urlWords(msg string, urls []place.URLSpan) []place.JudgedWord {
	var out []place.JudgedWord
	for _, u := range urls {
		if rel, hidden := place.URLAddressHidden(msg[u.From:u.To], j.addresses()); hidden {
			out = append(out, place.JudgedWord{Word: place.StoreWord{Word: msg[u.From:u.To], At: u.From, Rel: rel}, Hidden: true})
		}
	}
	return out
}

// storeOrSpace: whether a key is one of the wiki's places: a store's
// (stores), one the settings name (people's Names: the main space, a made
// space's or a user's private one, its store listed or not), the home of a
// user they have, or a made space's whose file is gone, its folder still
// there (UnlistedSpaces, asked once). Every key where the places can't be
// told: the stores are unknown (stores holds none, or "" alone, as of a git
// wiki whose store couldn't be opened, where SQLite's one store "" keeps
// every space), the spaces' files unread or their folder unlisted, or
// UnlistedSpaces fails.
func (ac *Access) storeOrSpace(stores map[storage.StoreKey]bool) func(key string) bool {
	s := ac.Settings()
	untold := s == nil || len(stores) == 0 || len(stores) == 1 && stores[""] && !ac.KeptWhole()
	if !untold {
		_, untold = s.Spaces().MadeUnread()
	}
	unlisted := sync.OnceValues(ac.UnlistedSpaces)
	return func(key string) bool {
		if untold || stores[storage.StoreKey(key)] || s.Names(key) {
			return true
		}
		if below, private := strings.CutPrefix(key, place.UserMark+"/"); private {
			user, _, _ := strings.Cut(below, "/")
			return key == place.UserFolder(user) && s.Names(place.UserMark+"/"+user)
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
	name := strings.TrimSuffix(rel, ".md") // a message names a page by its slug or its file
	p := ac.PlaceOf(name)
	if p.WikiGuide() {
		name += ".md" // its file, as the history is asked of files (seesPathIn)
	}
	return ac.Sees(p, user) && ac.CanSeeInHistory(user, name)
}
