// Pages and tasks taken out of the index and its cache file, of a space
// deleted for good (the search's DropSpace).

package semantic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

// Drop takes the pages gone says to, and the tasks there says aren't there,
// out of the index, with the vectors only they used, embedding nothing, and
// then out of its cache file (DropSaved; a damaged one is written anew from
// the index). A sync that runs is ended (endSyncs), as the caller holds
// every write of the wiki up, and the worker told to sync again after it:
// what the ended one had left is embedded then. One at a time, under the
// wiki's page lock: of two at once, the second would wait for a whole sync
// that began between them.
func (x *Index) Drop(gone func(slug string) bool, there func(taskID string) bool) error {
	x.endSyncs()
	x.syncMu.Lock()
	defer x.Poke()
	defer x.syncMu.Unlock()
	x.newSyncs()
	pages, tasks := maps.Clone(x.pages), maps.Clone(x.tasks)
	maps.DeleteFunc(pages, func(slug string, _ *semPage) bool { return gone(slug) })
	maps.DeleteFunc(tasks, func(id, _ string) bool { return !there(id) })
	order := slices.DeleteFunc(slices.Clone(x.taskOrder), func(id string) bool { return !there(id) })
	x.takeState(pages, tasks, order, nil)
	damaged, err := dropSaved(x.CachePath, gone, there)
	if damaged {
		if err = x.saveCache(); err != nil {
			err = fmt.Errorf("the semantic search's cache can't be written: %w", err)
		}
	}
	return err
}

// endSyncs ends the sync that runs, and one that waits for syncMu once it
// has it: after the batch it is in, its download at once.
func (x *Index) endSyncs() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.endSync()
}

// newSyncs: the syncs from now on run to their end again (endSyncs).
func (x *Index) newSyncs() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.syncCtx, x.endSync = context.WithCancel(context.Background())
}

// DropSaved takes the pages gone says to, and the tasks there says aren't
// there, out of the cache file at path, with the vectors only they used;
// all else of it stays as it is, whatever model or version it is of. No
// file is nothing to do. A damaged one, which isn't a cache, is deleted: no
// Index takes it, and the next makes it anew. One that can't be read is an
// error and stays. Called while no Index has the file.
func DropSaved(path string, gone func(slug string) bool, there func(taskID string) bool) error {
	damaged, err := dropSaved(path, gone, there)
	if damaged {
		if err = os.Remove(path); err != nil {
			err = fmt.Errorf("the semantic search's cache, which is damaged, can't be deleted: %w", err)
		}
	}
	return err
}

// dropSaved: DropSaved, but a damaged file left as it is, for the caller.
// Called while no Index writes the file (its syncMu held, or none made).
func dropSaved(path string, gone func(slug string) bool, there func(taskID string) bool) (damaged bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("the semantic search's cache can't be read: %w", err)
	}
	c, err := readSaved(b)
	if err != nil {
		return true, nil
	}
	if !c.drop(gone, there) {
		return false, nil
	}
	if b, err = c.text(); err == nil {
		err = writeCache(path, b)
	}
	if err != nil {
		return false, fmt.Errorf("the semantic search's cache can't be written: %w", err)
	}
	return false, nil
}

// savedCache: a cache file as DropSaved changes it: its members, the three
// it changes read, every other as it was written.
type savedCache struct {
	file    map[string]json.RawMessage
	pages   map[string]*semPage
	tasks   map[string]string
	vectors map[string]json.RawMessage
}

// readSaved: the cache file b; an error where it isn't one, or has no pages.
func readSaved(b []byte) (c savedCache, err error) {
	if err := json.Unmarshal(b, &c.file); err != nil {
		return c, err
	}
	if c.file["pages"] == nil {
		return c, errors.New("no pages")
	}
	for name, into := range map[string]any{"pages": &c.pages, "tasks": &c.tasks, "vectors": &c.vectors} {
		if text := c.file[name]; text != nil {
			if err := json.Unmarshal(text, into); err != nil {
				return c, err
			}
		}
	}
	return c, nil
}

// drop: the pages gone says to and the tasks there says aren't there taken
// out, with the vectors only they used; whether there was one.
func (c savedCache) drop(gone func(slug string) bool, there func(taskID string) bool) bool {
	had := len(c.pages) + len(c.tasks)
	dropped, used := map[string]bool{}, map[string]bool{}
	maps.DeleteFunc(c.pages, func(slug string, p *semPage) bool {
		out, of := gone(slug), used
		if out {
			of = dropped
		}
		if p != nil {
			for _, chunk := range p.Chunks {
				of[chunk[0]] = true
			}
		}
		return out
	})
	maps.DeleteFunc(c.tasks, func(id, hash string) bool {
		if there(id) {
			used[hash] = true
			return false
		}
		dropped[hash] = true
		return true
	})
	maps.DeleteFunc(c.vectors, func(hash string, _ json.RawMessage) bool { return dropped[hash] && !used[hash] })
	return len(c.pages)+len(c.tasks) != had
}

// text: the file's text, with the members changed.
func (c savedCache) text() ([]byte, error) {
	for name, now := range map[string]any{"pages": c.pages, "tasks": c.tasks, "vectors": c.vectors} {
		if c.file[name] != nil {
			b, err := json.Marshal(now)
			if err != nil {
				return nil, err
			}
			c.file[name] = b
		}
	}
	return json.Marshal(c.file)
}
