// Package wikiarchive writes and reads the file a whole wiki moves in
// (Moving a wiki in docs/spec/deployment.md): a gzipped tar with one folder,
// wiki/, that holds a clone of each of the wiki's git repositories at its
// folder (the folder relative to ZONE_DATA, "" for wiki/ itself), in
// .zone/archive.json the list of those repositories and the format of the
// wiki's files (ListName), in .zone/config its settings file, in
// .zone/watch/ and .zone/seen/ a file a user with what is theirs alone
// (UserFolders: where Zonewiki keeps them, beside the settings, however
// the wiki keeps its repositories), and in .zone/spaces/ a file a space
// with its member list, and a folder ~<user> of each user's private
// spaces' files, with .zone/spaces.log (SpacesFolder). An archive
// that is without something of the wiki says so in LeftOutName.
//
// Format 3 says the format of the wiki's files in its list; format 2 has
// the list without it; format 1, written before either, has none and one
// repository at wiki/. Write writes format 3, Read reads all three.
//
// Reading takes an archive for what anyone may have made: of all it holds,
// only the repositories' history (their objects and refs), the list, the
// settings file, the users' files and the spaces' files are written out, as
// plain files; the repositories' config, their hooks and their work trees
// stay in the archive.
//
// What makes reading safe isn't tar's, so it is in two parts (unpack.go,
// source.go): a source of entries (Tar, or Zip) and one unpacking with
// every check (Unpack), told by its caller what to keep. Read is the wiki's
// caller.
package wikiarchive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Top: the one folder an archive holds.
const Top = "wiki"

// LeftOutName: the file of wiki/ that says, to whoever unpacks an archive,
// what its export left out; none where that was nothing. No space's folder
// has such a name (capitals, a dot), and a build that doesn't know it
// passes it by (v0.9.1 does; anything beside wiki/ it refuses). Read notes
// it (Found.LeftOut) and leaves it in the archive.
const LeftOutName = "NOT-IN-THIS-EXPORT.txt"

// ConfigMax: the biggest settings file an archive may hold. Zonewiki's own is a
// few lines a user.
const ConfigMax = 4 << 20

// Format: the format Write writes. ListName: the file of wiki/.zone/ that
// lists an archive's repositories (format 2 on; one of format 1 has none);
// ListMax: the biggest it may be. A build that reads the list refuses
// one of a format above its own, so one that can't read what the
// wiki's format says (the list's Wiki) never takes it; that closes only
// builds between list format 2 and this one, none released. A release
// that reads no list (v0.8) refuses an archive from this build by other
// routes: a whole wiki's because its .zone-format says a format above
// its own, one kept per space because it has no repository at wiki/.git.
const (
	Format   = 3
	ListName = "archive.json"
	ListMax  = 64 << 10
)

// List: what ListName holds: the archive's format, the format of the
// wiki's files (Wiki: the number its .zone-format said, 0 for none;
// format 3 on) and its repositories, each by its folder relative to
// ZONE_DATA ("": the top), whose clone, with its git data in .git, is at
// wiki/<folder>.
type List struct {
	Format int  `json:"format"`
	Wiki   *int `json:"wiki_format,omitempty"`
	// Unnamed: the wiki has not been named yet, as its format file says
	// beside unnamedFormat ("4 unnamed"); without the key it has.
	Unnamed bool   `json:"unnamed,omitempty"`
	Repos   []Repo `json:"repos"`
}

// unnamedFormat: the one format of a wiki's files whose format file says
// that the wiki is not named yet (List.Unnamed; store.ReposFormat).
const unnamedFormat = 4

// Repo: one repository of an archive's List.
type Repo struct {
	Folder string `json:"folder"`
}

// UserFolders: the folders of .zone/ that hold a file a user,
// <user>.json, with what is that user's alone and not in the wiki's
// history: what they watch and want mailed, and what they have seen of the
// tasks' news. UserFileMax: the biggest such file an archive may hold.
var UserFolders = []string{"watch", "seen"}

const UserFileMax = 1 << 20

// SpacesFolder, SpacesLog: the folder of .zone/ that holds a file a
// space, with its member list, and the file of their changes, which an
// archive holds beside the history. SpaceFileMax, SpacesLogMax: the
// biggest of each an archive may hold.
const (
	SpacesFolder = "spaces"
	SpacesLog    = "spaces.log"
	SpaceFileMax = 1 << 20
	SpacesLogMax = 64 << 20
)

// StateFormatName: the file of wiki/.zone/ where a wiki's folder says its
// format (.zone/format); StateFormatMax: the biggest Read keeps. An
// export writes none (the List says the format), so Read keeps one it
// meets for the import to judge, the format it says read
// (Found.StateFormat).
const (
	StateFormatName = "format"
	StateFormatMax  = 64
)

// spaceFileRE: what a space's file in SpacesFolder may be called: a
// space's name (lowercase letters, digits and hyphens, at most 40), main
// among them. Whether it is one a space may have is the caller's to check.
var spaceFileRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// privateSpacesRE: what a user's folder of private space files in
// SpacesFolder may be called: ~ and a user's name as written.
var privateSpacesRE = regexp.MustCompile(`^~[a-z0-9]+(-[a-z0-9]+)*$`)

// isSpacesFile: rel (under wiki/) names a space's file
// (.zone/spaces/<name>), a user's private space's file
// (.zone/spaces/~<user>/<name>) or the file of their changes
// (.zone/spaces.log).
func isSpacesFile(rel []string) bool {
	if len(rel) < 2 || rel[0] != ".zone" {
		return false
	}
	switch len(rel) {
	case 2:
		return rel[1] == SpacesLog
	case 3:
		return rel[1] == SpacesFolder && spaceFileRE.MatchString(rel[2])
	case 4:
		return rel[1] == SpacesFolder && privateSpacesRE.MatchString(rel[2]) && spaceFileRE.MatchString(rel[3])
	}
	return false
}

// isUserFile: rel (under a repository's folder or wiki/) names a user's file: .zone/<one of
// UserFolders>/<name>.json.
func isUserFile(rel []string) bool {
	return len(rel) == 3 && rel[0] == ".zone" && slices.Contains(UserFolders, rel[1]) &&
		strings.HasSuffix(rel[2], ".json") && !strings.HasPrefix(rel[2], ".")
}

// ErrTooBig: the archive unpacks to more than Read was given.
var ErrTooBig = errors.New("the archive holds more than fits")

// TooManyError: the archive holds more entries than Rules.MaxEntries, in
// its words ("not a zip of notes: it holds more than 20000 entries"),
// for a caller who says it in its own (errors.As).
type TooManyError struct {
	Not string
	Max int
}

func (e *TooManyError) Error() string {
	return fmt.Sprintf("%s: it holds more than %d entries", e.Not, e.Max)
}

// Write writes dir, the clones of a wiki's repositories at their folders
// (repos, "" for dir itself) with its settings file, to w as an archive of
// format 2, its List first. Only files and folders go in: anything else in
// dir (a link, a device) is an error, since a reader refuses it, and so is
// a list a reader would refuse (checkList). Whether each folder listed
// holds a clone isn't checked here: the export clones each before it writes
// (cloneWiki in go/transfer.go), and a mismatch is caught by Read, which
// refuses a listed folder without a history, so an import of such an
// archive writes nothing; tests/test_transfer.py's export-then-import
// round trips catch it before a release.
//
// wikiFormat, unnamed: the format of the wiki's files, and whether its
// format file says it is not named yet.
func Write(w io.Writer, dir string, repos []string, wikiFormat int, unnamed bool) error {
	zw := gzip.NewWriter(w)
	tw := tar.NewWriter(zw)
	if err := writeList(tw, repos, wikiFormat, unnamed); err != nil {
		return err
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := Top
		if rel != "." {
			name += "/" + filepath.ToSlash(rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/",
				Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()})
		case info.Mode().IsRegular():
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name,
				Mode: int64(info.Mode().Perm()), ModTime: info.ModTime(), Size: info.Size()}); err != nil {
				return err
			}
			// CopyN: a file that grew since its size was read doesn't break
			// the archive (a shrunk one is an error, as it should be).
			_, err = io.CopyN(tw, f, info.Size())
			return err
		}
		return fmt.Errorf("%s is neither a file nor a folder", rel)
	})
	if err == nil {
		err = tw.Close()
	}
	if err == nil {
		err = zw.Close()
	}
	return err
}

// writeList writes the List of repos and the wiki's format (and whether it
// is unnamed: List.Unnamed) to tw, as
// wiki/.zone/ListName.
func writeList(tw *tar.Writer, repos []string, wikiFormat int, unnamed bool) error {
	list := List{Format: Format, Wiki: &wikiFormat, Unnamed: unnamed}
	for _, folder := range repos {
		list.Repos = append(list.Repos, Repo{Folder: folder})
	}
	if err := checkList(list); err != nil {
		return fmt.Errorf("the list of repositories %v", err)
	}
	text, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	text = append(text, '\n')
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: Top + "/.zone/" + ListName, Mode: 0o600,
		ModTime: time.Now(), Size: int64(len(text))}); err != nil {
		return err
	}
	_, err = tw.Write(text)
	return err
}

// Found: what Read took from an archive.
type Found struct {
	Config bool     // the settings file, at wiki/.zone/config under the folder read into
	Bytes  int64    // what was written
	Format int      // the archive's: 1 without a List, else the List's
	Repos  []string // its repositories' folders, as its List has them; [""] for format 1
	// The format of the wiki's files as the List says it (HasWikiFormat:
	// format 3 on; 0, its folder had no .zone-format). An older archive
	// doesn't say: its top's repository's .zone-format does.
	WikiFormat    int
	HasWikiFormat bool
	Unnamed       bool // the List says the wiki is not named yet
	LeftOut       bool // it holds a list of what its export left out (LeftOutName)
	// StateFormat: the format the archive's wiki/.zone/StateFormatName
	// says (0: it holds none); one that says anything but a format is an
	// error of Read's.
	StateFormat int
}

// Read unpacks the archive r into dir/wiki: each repository's history
// (<folder>/.git/HEAD, .git/packed-refs, .git/objects/, .git/refs/), the
// list of them (.zone/ListName), the settings file (.zone/config), the
// users' files (<folder>/.zone/<UserFolders>: whose they are and what they
// may hold is the caller's to check), the spaces' files (SpacesFolder,
// SpacesLog: the same) and a format file
// (.zone/StateFormatName, StateFormatMax), and nothing else of it. dir must be the caller's
// own and empty. max is how many bytes may be written (0: any number); past
// it Read stops with ErrTooBig. The settings file has a limit of its own
// (ConfigMax), and so have the list (ListMax), a user's file (UserFileMax),
// a space's (SpaceFileMax) and the spaces' log (SpacesLogMax).
//
// An archive that isn't one of a wiki is an error: something beside wiki/,
// a name that leads out of it, a link or a device where the history or the
// settings file should be, the same file twice, a list that can't be read
// or of a newer format, a repository it lists without its history in it, a
// history or a user's file in a folder it doesn't list (format 1: anywhere
// but at wiki/). What was written by then is left for the caller to remove
// with dir.
func Read(r io.Reader, dir string, max int64) (Found, error) {
	rd := reading{at: map[string]*held{}}
	n, err := Unpack(Tar(r), dir, Rules{Not: "not a Zonewiki export", MaxBytes: max, Keep: rd.keep})
	rd.found.Bytes = n
	if err != nil {
		return rd.found, err
	}
	return rd.found, rd.checkRepos(dir)
}

// reading: what Read has met in an archive so far.
type reading struct {
	found  Found
	list   string           // the List's name in the archive, as written under the folder read into; "": none
	format string           // the same of a format file (StateFormatName); "": none
	at     map[string]*held // by folder: what is kept of a repository there
}

// held: what an archive holds in a folder of a repository's: its history,
// and the users' files kept there (their names under wiki/). A folder
// with users' files and no history is a work tree's (checkRepos).
type held struct {
	git, head, objects bool
	users              []string
}

// keep: Rules.Keep of Read: the files of the archive's .zone/ (the list,
// the settings file, the spaces' files), and each repository's
// (keepRepo).
func (rd *reading) keep(name []string, kind Kind) (Take, error) {
	if name[0] != Top {
		return Take{}, fmt.Errorf("not a Zonewiki export: it holds %q beside %s/", name[0], Top)
	}
	rel := name[1:]
	if len(rel) >= 2 && rel[0] == ".zone" {
		if max, ok := stateFileMax[rel[1]]; ok {
			return rd.keepStateFile(name[:3], kind, max, len(rel) > 2)
		}
	}
	switch {
	case len(rel) == 1 && rel[0] == LeftOutName && kind == File:
		rd.found.LeftOut = true
		return Take{}, nil
	case isSpacesFile(rel) && kind == File && len(rel) > 2:
		return Take{Keep: true, Max: SpaceFileMax, Private: true}, nil
	case isSpacesFile(rel) && kind == File:
		return Take{Keep: true, Max: SpacesLogMax, Private: true}, nil
	case isUserFile(rel) && kind == File:
		// Where Zonewiki keeps them, whether the top is a repository of
		// the archive's or not (a wiki kept in a store per space).
		return Take{Keep: true, Max: UserFileMax, Private: true}, nil
	}
	return rd.keepRepo(rel, kind), nil
}

// stateFileMax: the files of the archive's wiki/.zone/ Read keeps by
// name (keepStateFile), each with the most it may hold.
var stateFileMax = map[string]int64{"config": ConfigMax, ListName: ListMax, StateFormatName: StateFormatMax}

// keepStateFile: keep's take of a file stateFileMax names (name in the
// archive), noted in what Read found; one there as a folder is refused,
// given as one or by what it holds (inside), and a link or a device is
// by Unpack.
func (rd *reading) keepStateFile(name []string, kind Kind, max int64, inside bool) (Take, error) {
	if kind == Folder || inside {
		return Take{}, fmt.Errorf("%s is a folder in the archive, not a file", strings.Join(name, "/"))
	}
	switch name[len(name)-1] {
	case "config":
		rd.found.Config = true
	case ListName:
		rd.list = strings.Join(name, "/")
	case StateFormatName:
		rd.format = strings.Join(name, "/")
	}
	return Take{Keep: true, Max: max, Private: true}, nil
}

// keepRepo: of what rel (under wiki/) names, a repository's history and
// its users' files are kept, wherever the repository is: checkRepos checks
// that the list names it. The work trees, the repositories' config and
// hooks are not read.
func (rd *reading) keepRepo(rel []string, kind Kind) Take {
	folder, rest, ok := repoPart(rel)
	if !ok || isUserFile(rest) && kind != File {
		return Take{}
	}
	h := rd.at[folder]
	if h == nil {
		h = &held{}
		rd.at[folder] = h
	}
	if isUserFile(rest) {
		h.users = append(h.users, strings.Join(rel, "/"))
		return Take{Keep: true, Max: UserFileMax, Private: true}
	}
	h.git = true
	isObjects := len(rest) > 1 && rest[1] == "objects"
	h.objects = h.objects || isObjects && (kind == Folder && len(rest) == 2 || kind == File && len(rest) > 2)
	h.head = h.head || kind == File && len(rest) == 2 && rest[1] == "HEAD"
	return Take{Keep: true}
}

// checkRepos: the archive's list read (readList), and what Read kept of
// repositories that list's: each it names with its history, no other
// history. A folder it doesn't name that holds what looks like users'
// files and no history is of a work tree (a page folder's .zone/watch/ in
// the history): those files are taken out again, as a work tree's are
// never written.
func (rd *reading) checkRepos(dir string) error {
	list, err := readList(dir, rd.list)
	if err != nil {
		return fmt.Errorf("not a Zonewiki export: its list of repositories (%s/.zone/%s) %v", Top, ListName, err)
	}
	rd.found.Format = list.Format
	if err := rd.readStateFormat(dir); err != nil {
		return err
	}
	if list.Wiki != nil {
		rd.found.WikiFormat, rd.found.HasWikiFormat = *list.Wiki, true
		rd.found.Unnamed = list.Unnamed
	}
	for _, repo := range list.Repos {
		rd.found.Repos = append(rd.found.Repos, repo.Folder)
	}
	for _, folder := range slices.Sorted(maps.Keys(rd.at)) {
		h := rd.at[folder]
		switch {
		case slices.Contains(rd.found.Repos, folder):
		case h.git:
			return fmt.Errorf("not a Zonewiki export: it holds a git repository in %s/%s, a folder its list of repositories doesn't name", Top, folder)
		default:
			for _, name := range h.users {
				if err := os.Remove(filepath.Join(dir, Top, filepath.FromSlash(name))); err != nil {
					return err
				}
			}
		}
	}
	listed := ""
	if rd.list != "" {
		listed = ", which its list of repositories names"
	}
	for _, folder := range rd.found.Repos {
		if h := rd.at[folder]; h == nil || !h.head || !h.objects {
			return fmt.Errorf("not a Zonewiki export: no git repository in it (%s/.git)%s", path.Join(Top, folder), listed)
		}
	}
	return nil
}

// readStateFormat: Found.StateFormat from the format file Read kept under
// dir, if it met one: a number from 1 (and a newline), as a wiki's
// folder has it; an error for anything else.
func (rd *reading) readStateFormat(dir string) error {
	if rd.format == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rd.format)))
	s := strings.TrimSpace(string(b))
	n, nerr := strconv.Atoi(s)
	switch {
	case err != nil:
	case nerr != nil || n < 1 || strconv.Itoa(n) != s:
		err = fmt.Errorf("it says %q, not a format", s)
	default:
		rd.found.StateFormat = n
		return nil
	}
	return fmt.Errorf("the archive's %s, a wiki's format file, can't be read (%v)", rd.format, err)
}

// readList: the List an archive was unpacked with into dir, by its name
// there, checked (checkList); for no name, one of format 1, with the one
// repository at the top. The error says what is wrong with it.
func readList(dir, name string) (List, error) {
	if name == "" {
		return List{Format: 1, Repos: []Repo{{Folder: ""}}}, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		return List{}, fmt.Errorf("can't be read: %v", err)
	}
	// encoding/json matches a key in any case and lets a repeated one win:
	// the keys are checked first, so every reader reads the same list.
	if err := listKeys(json.NewDecoder(bytes.NewReader(b))); err != nil {
		return List{}, fmt.Errorf("can't be read (%v)", err)
	}
	var list List
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&list); err != nil {
		return List{}, fmt.Errorf("can't be read (%v)", err)
	}
	if d.More() {
		return List{}, errors.New("can't be read (it holds more than one JSON value)")
	}
	return list, checkList(list)
}

// listKeyNames: the keys a List's JSON has, as written.
var listKeyNames = map[string]bool{"format": true, "wiki_format": true, "unnamed": true, "repos": true, "folder": true}

// listKeys: the next JSON value of d holds, in each of its objects, only
// keys of listKeyNames, spelt as there, and none twice.
func listKeys(d *json.Decoder) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, _ := k.(string)
			switch {
			case !listKeyNames[key]:
				return fmt.Errorf("the key %q, which a list doesn't have", key)
			case seen[key]:
				return fmt.Errorf("the key %q twice", key)
			}
			seen[key] = true
			if err := listKeys(d); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for d.More() {
			if err := listKeys(d); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = d.Token() // the object's or the array's end
	return err
}

// checkList: list is one of format 2 or Format: the wiki's format said
// (as a number, 0 or more) in Format and not in 2, not named yet only in
// unnamedFormat; at least one
// repository, each in a folder a repository may have (repoFolderOK),
// none twice.
func checkList(list List) error {
	switch {
	case list.Format > Format:
		return fmt.Errorf("is of format %d, which a newer Zonewiki wrote: import it with that", list.Format)
	case list.Format == 1:
		return errors.New("says format 1, which has no list")
	case list.Format != 2 && list.Format != Format:
		return fmt.Errorf("is of an unknown format (%d)", list.Format)
	}
	if err := checkListWiki(list); err != nil {
		return err
	}
	if len(list.Repos) == 0 {
		return errors.New("names no repository")
	}
	seen := map[string]bool{}
	for _, repo := range list.Repos {
		if !repoFolderOK(repo.Folder) {
			return fmt.Errorf("names the folder %q, which no repository may have", repo.Folder)
		}
		if seen[repo.Folder] {
			return fmt.Errorf("names the folder %q twice", repo.Folder)
		}
		seen[repo.Folder] = true
	}
	return nil
}

// checkListWiki: checkList of what list says of the wiki's files.
func checkListWiki(list List) error {
	switch {
	case list.Format == 2 && list.Wiki != nil:
		return errors.New("says the format of the wiki's files, which one of format 2 doesn't")
	case list.Format == Format && list.Wiki == nil:
		return fmt.Errorf("doesn't say the format of the wiki's files, which one of format %d does", Format)
	case list.Wiki != nil && *list.Wiki < 0:
		return fmt.Errorf("says the wiki's files are in format %d, which none is", *list.Wiki)
	case list.Unnamed && (list.Wiki == nil || *list.Wiki != unnamedFormat):
		return fmt.Errorf("says the wiki is unnamed, which only one whose files are in format %d is", unnamedFormat)
	}
	return nil
}

// repoFolderOK: folder could hold a repository of a wiki: "" (the top), or
// a path of folders, none of them hidden (.git, .zone) or empty, without
// "..", a backslash or a control character.
func repoFolderOK(folder string) bool {
	if folder == "" {
		return true
	}
	if len(folder) > 500 {
		return false
	}
	for _, part := range strings.Split(folder, "/") {
		if part == "" || strings.HasPrefix(part, ".") ||
			strings.ContainsFunc(part, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\\' }) {
			return false
		}
	}
	return true
}

// repoPart: rel (under wiki/) as the folder of a repository and what of it
// rel is, its history (isHistory) or a user's file (isUserFile); ok false
// for anything else (a work tree's file, a repository's config).
func repoPart(rel []string) (folder string, rest []string, ok bool) {
	for i, part := range rel {
		if !strings.HasPrefix(part, ".") {
			continue
		}
		ok = isHistory(rel[i:]) || isUserFile(rel[i:])
		if !ok || !repoFolderOK(strings.Join(rel[:i], "/")) {
			return "", nil, false
		}
		return strings.Join(rel[:i], "/"), rel[i:], true
	}
	return "", nil, false
}

// isHistory: rel (under wiki/) is of the repository's history: what names
// its commits and what holds them. Not its config, hooks, index or info/,
// which say what git runs and where else it looks, and not
// objects/info/alternates, which names other folders to read objects from.
func isHistory(rel []string) bool {
	if len(rel) == 0 || rel[0] != ".git" {
		return false
	}
	switch {
	case len(rel) == 1:
		return true
	case len(rel) == 2:
		return rel[1] == "HEAD" || rel[1] == "packed-refs" || rel[1] == "objects" || rel[1] == "refs"
	case rel[1] == "refs":
		return true
	case rel[1] == "objects":
		return !(rel[2] == "info" && len(rel) > 3 && strings.HasSuffix(rel[3], "alternates"))
	}
	return false
}
