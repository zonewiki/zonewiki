// The format's rewrite of the users' watch files, .zone/watch/<user>.json
// (design-6c section 8, piece 6c4a): every page and folder key moved as
// the plan moves its path, what can't be placed dropped and counted,
// the commits seen reset to the first of each page's new repo once that is
// made (BindFirstShas), and what the format doesn't know kept byte for
// byte.

package reformat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"

	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
)

// watchDir: the folder of the watch files in .zone (shared.WatchDir).
const watchDir = "watch"

// watchFiles: the watch files of in.Old re-keyed for in.Plan: those that
// change, by their names in .zone, and how many entries were dropped
// (watchedRekeyed) by whose file they were in (nil: none).
func watchFiles(in StateIn) (map[string][]byte, map[string]int, error) {
	var dropped map[string]int
	written, err := eachWatchFile(in.Old, func(user string, raw []byte) ([]byte, error) {
		out, n, err := in.Plan.watchedRekeyed(user, raw)
		if n > 0 && err == nil {
			if dropped == nil {
				dropped = map[string]int{}
			}
			dropped[user] = n
		}
		return out, err
	})
	if err != nil {
		return nil, nil, err
	}
	return written, dropped, nil
}

// eachWatchFile: each watch file of the .zone zone as rewrite makes it of
// its user and its bytes, by its name in .zone, those it changes alone
// (nil: as it is). A file that can't be read or isn't a watch file
// refuses the whole state, naming it: never read as no watches, which
// would lose what the user watches. An empty one (0 bytes) is no
// watches, as shared.ReadWatched reads it, and stays as it is.
func eachWatchFile(zone fs.FS, rewrite func(user string, raw []byte) ([]byte, error)) (map[string][]byte, error) {
	entries, err := fs.ReadDir(zone, watchDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s can't be listed, so what the users watch can't be carried over: %w", watchDir, err)
	}
	written := map[string][]byte{}
	for _, e := range entries {
		user, isWatch := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !isWatch {
			continue
		}
		name := watchDir + "/" + e.Name()
		raw, err := fs.ReadFile(zone, name)
		if err == nil && len(raw) == 0 {
			continue
		}
		var out []byte
		if err == nil {
			out, err = rewrite(user, raw)
		}
		if err != nil {
			return nil, fmt.Errorf("%s can't be carried over: fix it by hand first, so that nothing it says is lost: %w", name, err)
		}
		if out != nil {
			written[name] = out
		}
	}
	return written, nil
}

// watchedRekeyed: user's watch file raw re-keyed (nil where nothing in it
// changes), and how many of its watch entries and mentions were dropped
// as nowhere in the new layout. Each key is moved as its page's or
// folder's path is (watchKeys, pageKey). watch: an entry that can't be
// placed (an orphan's, a folder spanning spaces) is dropped, never put
// where a guess would. seen, and read's seen: the commit left the old
// history's until its repo's first is known (watchedBound). mentions, and read's: sha
// cleared (that commit is in the archive alone), at and by kept, so the
// mention stays unread. lists and asks follow a --rename alone (listKey,
// askKey). Every other key (mail, editor, unfollowed, those this version
// doesn't know) is kept byte for byte; so is a known one that doesn't
// change.
func (pl *Plan) watchedRekeyed(user string, raw []byte) ([]byte, int, error) {
	rw, err := watchRewriteOf(raw)
	if err != nil {
		return nil, 0, err
	}
	seen := func(slug string, v shared.SeenAt) (string, shared.SeenAt, error) {
		moved, _, _ := pl.pageKey(slug)
		return moved, v, nil
	}
	mention := func(slug string, v shared.PageMention) (string, shared.PageMention, error) {
		moved, _, _ := pl.pageKey(slug)
		v.Sha = ""
		return moved, v, nil
	}
	watchField(rw, "watch", true, func(w map[string]int64) (map[string]int64, int, error) {
		w, n := pl.watchRekeyed(user, w)
		return w, n, nil
	})
	watchField(rw, "seen", false, func(m map[string]shared.SeenAt) (map[string]shared.SeenAt, int, error) {
		return rekeyed(m, seen)
	})
	watchField(rw, "mentions", true, func(m map[string]shared.PageMention) (map[string]shared.PageMention, int, error) {
		return rekeyed(m, mention)
	})
	watchField(rw, "read", false, func(v *shared.MarkReadUndo) (*shared.MarkReadUndo, int, error) {
		var err error
		if v != nil {
			if v.Mentions, _, err = rekeyed(v.Mentions, mention); err == nil {
				v.Seen, _, err = rekeyed(v.Seen, seen)
			}
		}
		return v, 0, err
	})
	watchField(rw, "lists", false, func(m map[string]string) (map[string]string, int, error) {
		return rekeyed(m, func(k, v string) (string, string, error) { return pl.listKey(k), v, nil })
	})
	watchField(rw, "asks", false, func(m map[string]shared.SpaceAsk) (map[string]shared.SpaceAsk, int, error) {
		return rekeyed(m, func(k string, v shared.SpaceAsk) (string, shared.SpaceAsk, error) { return pl.askKey(k), v, nil })
	})
	switch {
	case rw.err != nil:
		return nil, 0, rw.err
	case !rw.changed:
		return nil, rw.dropped, nil
	}
	return watchedText(rw.top), rw.dropped, nil
}

// watchedBound: the watch file raw, re-keyed already (watchedRekeyed),
// with the commit of each page in seen and read's seen the first of the
// page's new repo (firstShas by key), its time kept, so that no watched
// page is news for the format alone; nil where nothing changes, every
// other key kept byte for byte. An error where a page's repo has no first
// commit known.
func watchedBound(raw []byte, firstShas map[string]string) ([]byte, error) {
	rw, err := watchRewriteOf(raw)
	if err != nil {
		return nil, err
	}
	seen := func(slug string, v shared.SeenAt) (string, shared.SeenAt, error) {
		key, _, ok := place.StoreOf(place.SpaceStores, slug)
		if !ok {
			return "", v, fmt.Errorf("%s is in no space's repo", slug)
		}
		if v.Sha = firstShas[key]; v.Sha == "" {
			return "", v, fmt.Errorf("no first commit is known for the repo %s, which %s is in", key, slug)
		}
		return slug, v, nil
	}
	watchField(rw, "seen", false, func(m map[string]shared.SeenAt) (map[string]shared.SeenAt, int, error) {
		return rekeyed(m, seen)
	})
	watchField(rw, "read", false, func(v *shared.MarkReadUndo) (*shared.MarkReadUndo, int, error) {
		var err error
		if v != nil {
			v.Seen, _, err = rekeyed(v.Seen, seen)
		}
		return v, 0, err
	})
	if rw.err != nil || !rw.changed {
		return nil, rw.err
	}
	return watchedText(rw.top), nil
}

// watchRewrite: a watch file's keys as watchedRekeyed and watchedBound rewrite them
// (top), the watch entries and mentions dropped so far, whether any key
// changed, and the first error, after which nothing more is done.
type watchRewrite struct {
	top     map[string]json.RawMessage
	dropped int
	changed bool
	err     error
}

// watchRewriteOf: the watch file raw to be rewritten; an error where it
// is none Zonewiki can read (a known key of another type too).
func watchRewriteOf(raw []byte) (*watchRewrite, error) {
	rw := &watchRewrite{}
	if err := json.Unmarshal(raw, &rw.top); err != nil {
		return nil, err
	}
	return rw, json.Unmarshal(raw, &shared.Watched{})
}

// watchField: rw's key name read as a T, made anew by rekey and put
// back (indented as Zonewiki writes the file) where it changed; a key
// rw lacks is left so. Where told, the entries rekey dropped count in
// rw's.
func watchField[T any](rw *watchRewrite, name string, told bool, rekey func(T) (T, int, error)) {
	raw, ok := rw.top[name]
	if !ok || rw.err != nil {
		return
	}
	var old, v T
	if rw.err = json.Unmarshal(raw, &old); rw.err != nil {
		return
	}
	_ = json.Unmarshal(raw, &v) // a copy of old, read the same way, for rekey to change
	v, n, err := rekey(v)
	if rw.err = err; err != nil || reflect.DeepEqual(old, v) {
		return
	}
	text, err := json.MarshalIndent(v, "  ", "  ")
	if rw.err = err; err != nil {
		return
	}
	rw.top[name], rw.changed = text, true
	if told {
		rw.dropped += n
	}
}

// rekeyed: m with each key and value as to makes them, an entry to
// gives no key dropped, and how many were. Keys are taken A–Z; where two
// give one key, the first's value is kept.
func rekeyed[V any](m map[string]V, to func(string, V) (string, V, error)) (map[string]V, int, error) {
	if m == nil {
		return nil, 0, nil
	}
	out, dropped := make(map[string]V, len(m)), 0
	for _, k := range slices.Sorted(maps.Keys(m)) {
		key, v, err := to(k, m[k])
		if err != nil {
			return nil, 0, err
		}
		if _, met := out[key]; key == "" {
			dropped++
		} else if !met {
			out[key] = v
		}
	}
	return out, dropped, nil
}

// watchedText: the watch file of top's keys, A–Z, each value's bytes as
// they are, indented as Zonewiki writes the file (shared.ChangeWatches).
func watchedText(top map[string]json.RawMessage) []byte {
	var b bytes.Buffer
	b.WriteString("{")
	for i, k := range slices.Sorted(maps.Keys(top)) {
		if i > 0 {
			b.WriteString(",")
		}
		name, _ := json.Marshal(k)
		b.WriteString("\n  ")
		b.Write(name)
		b.WriteString(": ")
		b.Write(top[k])
	}
	b.WriteString("\n}\n")
	return b.Bytes()
}

// pageKey: where the page slug goes (Moved: its new slug) and the key of
// its repo; false for an orphan's.
func (pl *Plan) pageKey(slug string) (moved, key string, ok bool) {
	key, _, rest, ok := pl.moved(slug)
	if !ok {
		return "", "", false
	}
	return path.Join(place.StoreFolder(key), rest), key, true
}

// spaceAt: the row of the spaces table whose old folder folder is
// (cleaned, its names folded as the old layout folds them); false for
// any other folder.
func (pl *Plan) spaceAt(folder string) (Space, bool) {
	clean := place.FoldName(path.Clean(folder))
	i := slices.IndexFunc(pl.Spaces, func(s Space) bool { return place.FoldName(s.Old) == clean })
	if i < 0 {
		return Space{}, false
	}
	return pl.Spaces[i], true
}

// watchRekeyed: user's watches w, each entry where watchKeys puts it,
// and how many were dropped (put nowhere). A page or folder watched
// twice is watched since the earlier.
func (pl *Plan) watchRekeyed(user string, w map[string]int64) (map[string]int64, int) {
	if w == nil {
		return nil, 0
	}
	out, dropped := make(map[string]int64, len(w)), 0
	for k, since := range w {
		keys := pl.watchKeys(user, k)
		if len(keys) == 0 {
			dropped++
		}
		for _, key := range keys {
			if had, met := out[key]; !met || since < had {
				out[key] = since
			}
		}
	}
	return out, dropped
}

// watchKeys: where user's watch entry key goes: a page's slug as pageKey
// moves it, a folder's ("<folder>/") its new folder's, a space's own
// folder its store's whole ("dev/"; asked first: spaces/~/alice/journal
// as a page is in alice's home, as a folder it is her space journal).
// User's own folder holding private spaces of theirs goes to each of
// those spaces' and their home's whole: all theirs alone, as it was.
// None for one that can't be placed: an orphan's, and one spanning
// spaces (spaces/, spaces/~/, the top, another user's folder holding a
// private space), which no one folder of the new layout is.
func (pl *Plan) watchKeys(user, key string) []string {
	folder, isFolder := strings.CutSuffix(key, "/")
	if !isFolder {
		if moved, _, ok := pl.pageKey(key); ok {
			return []string{moved}
		}
		return nil
	}
	if sp, ok := pl.spaceAt(folder); ok {
		held := pl.heldSpaces(sp.Key)
		if len(held) > 1 && place.FoldName(user) != held[0].Place.Name {
			return nil
		}
		keys := make([]string, len(held))
		for i, s := range held {
			keys[i] = place.StoreFolder(s.Key) + "/"
		}
		return keys
	}
	if moved, ok := pl.Moved(folder); ok {
		return []string{moved + "/"}
	}
	return nil
}

// heldSpaces: the spaces whose old folder lies in that of the space of
// key, the space itself first: a user's home with each private space of
// theirs, any other space alone.
func (pl *Plan) heldSpaces(key string) []Space {
	i := slices.IndexFunc(pl.Spaces, func(s Space) bool { return s.Key == key })
	if i < 0 { // moved gives only keys of the table; none would drop the watch
		return nil
	}
	held := []Space{pl.Spaces[i]}
	if p := held[0].Place; p.Kind == place.OfUser && p.Space == "" {
		for _, s := range pl.Spaces {
			if s.Place.Kind == place.OfUser && s.Place.Name == p.Name && s.Place.Space != "" {
				held = append(held, s)
			}
		}
	}
	return held
}

// listKey: a followed list's key (shared.ListFollowKey: its owner's
// text, "#", its name) as the run's renames make it, its names folded
// as the old layout folds a folder's. An owner's text
// names no folder (taskmodel.Owner: "" everyone's, a user's name,
// "@<space>", "<user>/<space>"), so it is the same under both layouts:
// only a renamed space's lists change their key.
func (pl *Plan) listKey(key string) string {
	text, name, ok := strings.Cut(key, "#")
	if !ok {
		return key
	}
	owner := taskmodel.ParseOwner(text)
	if g, ok := owner.Group(); ok {
		if to := pl.renamed(place.Place{Kind: place.OfSpace, Name: place.FoldName(g)}); to.Name != place.FoldName(g) {
			return taskmodel.SpaceOwner(to.Name).String() + "#" + name
		}
	} else if space, ok := owner.Space(); ok {
		user, _ := owner.User()
		user, space = place.FoldName(user), place.FoldName(space)
		if to := pl.renamed(place.Place{Kind: place.OfUser, Name: user, Space: space}); to.Space != space {
			return taskmodel.PrivateSpaceOwner(user, to.Space).String() + "#" + name
		}
	}
	return key
}

// askKey: an ask's key (spaces' askKey: the made space's name, "/", the
// asker's) as the run's renames make it, the space's name folded.
func (pl *Plan) askKey(key string) string {
	space, asker, ok := strings.Cut(key, "/")
	if !ok {
		return key
	}
	if to := pl.renamed(place.Place{Kind: place.OfSpace, Name: place.FoldName(space)}); to.Name != place.FoldName(space) {
		return to.Name + "/" + asker
	}
	return key
}
