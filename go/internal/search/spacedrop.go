// What the search keeps of a space beside its folder, dropped when the
// space is deleted for good (the spaces' DropSpacePlaces is handed it).

package search

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/place"
	"zonewiki/internal/semantic"
	"zonewiki/internal/storage"
)

// DropSpace: what the search keeps of the space key deleted: its index
// files, its pages and tasks in the semantic search's cache, and the lines
// of the query log that name it. One that fails stops none of the others;
// every error, joined. The space's file and folder are gone and the
// settings read again by then, so no search makes them anew. Takes each
// place's own lock; called with none of the task files' or the settings'
// held, as it asks which tasks there are.
func (sr *Search) DropSpace(key storage.StoreKey) error {
	return errors.Join(sr.dropSpaceIndex(key), sr.dropSpaceVectors(key), sr.dropSpaceQueries(key))
}

// belowKey: slug names a page of the space key. By its spelling: a space
// whose name differs in case is another.
func belowKey(slug string, key storage.StoreKey) bool {
	return strings.HasPrefix(slug, string(key)+"/")
}

// dropSpaceIndex: the space's index files deleted (PlacePath: only a made
// space has any), with their folder, a link in its place itself, and the
// indexes kept of its places forgotten: the next search splits the docs
// anew.
func (sr *Search) dropSpaceIndex(key storage.StoreKey) error {
	dir := sr.StatePath("index", groupIndexes, string(key))
	for _, c := range []*IndexCache{&sr.SearchIndexCache, &sr.ChunkIndexCache} {
		c.Mu.Lock()
		c.arranged, c.found = false, nil
		for p, docs := range c.Places {
			if docs.Path != "" && filepath.Dir(docs.Path) == dir {
				delete(c.Places, p)
			}
		}
		c.Mu.Unlock()
	}
	if strings.Contains(string(key), "/") {
		return nil
	}
	err := os.RemoveAll(dir)
	if err == nil {
		err = atomicfile.SyncDirs(sr.Cfg.Data, dir)
	}
	if err != nil {
		return fmt.Errorf("the space's search index can't be deleted: %w", err)
	}
	return nil
}

// dropSpaceVectors: the space's pages, and every task that is no more,
// taken out of the semantic search's cache, of the index that runs or, with
// none, of the file an earlier one left. A task that can't be read just now
// goes too, and one an earlier Zonewiki's cache has by its id alone
// (semTaskKey); each is embedded again.
func (sr *Search) dropSpaceVectors(key storage.StoreKey) error {
	now, _ := sr.semanticTasks()
	ids := make(map[string]bool, len(now))
	for _, t := range now {
		ids[t.ID] = true
	}
	gone := func(slug string) bool { return belowKey(slug, key) }
	there := func(id string) bool { return ids[id] }
	path := sr.StatePath("index", "embeddings.json")
	var err error
	if sr.Semantic != nil {
		path = sr.Semantic.CachePath
		err = sr.Semantic.Drop(gone, there)
	} else {
		err = semantic.DropSaved(path, gone, there)
	}
	if err != nil {
		return err
	}
	// Written without a sync; synced where unchanged too, as a run before
	// may have failed at it.
	if err := atomicfile.SyncFiles(sr.Cfg.Data, path); err != nil {
		return fmt.Errorf("the semantic search's cache can't be synced: %w", err)
	}
	return nil
}

// olderQueries: the query log's file before the one written now
// (QueryLogMax), beside it.
const olderQueries = "queries.1.jsonl"

// dropSpaceQueries: the lines of the query log and of its older file whose
// query, folder or results name the space taken out, every other line as it
// is, under the log's lock. A line that doesn't parse (one a kill cut off,
// with the next written onto it) goes too: it may name the space, and no
// reader takes it. A file that can't be read is an error and stays.
func (sr *Search) dropSpaceQueries(key storage.StoreKey) error {
	sr.queryLogMu.Lock()
	defer sr.queryLogMu.Unlock()
	var errs []error
	for _, path := range []string{sr.QueryLogPath(), filepath.Join(filepath.Dir(sr.QueryLogPath()), olderQueries)} {
		if err := dropQueriesOf(path, key); err != nil {
			errs = append(errs, fmt.Errorf("the query log %s: %w", filepath.Base(path), err))
		}
	}
	return errors.Join(errs...)
}

// dropQueriesOf: dropSpaceQueries for the file at path.
func dropQueriesOf(path string, key storage.StoreKey) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var kept strings.Builder
	for line := range bytes.Lines(b) {
		var e queryLogEntry
		if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &e) == nil && !e.names(key) {
			kept.Write(line)
		}
	}
	if kept.Len() == len(b) {
		return nil
	}
	return atomicfile.WriteDurable(path, kept.String(), 0o600)
}

// names: the entry names the space key: its folder or a result is in it, or
// its query has the key as a name of its own (namesKey).
func (e queryLogEntry) names(key storage.StoreKey) bool {
	if e.Under == string(key) || belowKey(e.Under, key) || namesKey(e.Q, string(key)) {
		return true
	}
	for _, r := range e.Results {
		if belowKey(r, key) {
			return true
		}
	}
	return false
}

// namesKey: text has key standing alone, or in a path (/dev/plan,
// https://wiki/dev/plan): no part of a longer name, and no private space of
// that name (~/alice/dev for dev).
func namesKey(text, key string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], key)
		if i < 0 {
			return false
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(key):])
		if (at == 0 || !inName(before) && before != '~') && (at+len(key) == len(text) || !inName(after)) &&
			(strings.Contains(key, "/") || !place.EndsInUserFolder(text[:at])) {
			return true
		}
		from = at + 1
	}
}

// inName: r can be part of a space's name.
func inName(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' }
