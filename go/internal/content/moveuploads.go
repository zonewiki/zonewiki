// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, worked out first without holding any file's bytes
// (planUploads), written where nothing serves them while the move may
// still stop (shareUploads), and put in place once it is made
// (stagedCopies.place); the moved page's links at the copies (takenText).
// Every form of link the wiki serves as an upload is found (uploadRefs).

package content

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// uploadPlan: what the pages of a move take along of the uploads they show
// (planUploads): the copies to make, each once, for each page moved (its
// old slug) the name in its new space's uploads of each file it takes
// (takenText), and the host of the wiki's own address (base-url; "" for
// none), with which a link is the wiki's own too.
type UploadPlan struct {
	Copies []uploadCopy
	names  map[string]map[string]string
	host   string
	synced bool          // each copy's bytes synced before it is closed (ZONE_SYNC: Config.Sync)
	files  storage.Files // the store the copies are read from, and where they go looked at
}

// uploadCopy: one upload a move takes along: the page that takes it first
// (for what a failure says), the file it is copied from (its rel), the file
// the copy goes to (its path on disk) and that file's rel, and whether that
// file holds the same bytes already (it was there).
type uploadCopy struct {
	page, Src, dest, Rel string
	There                bool
}

// copyKey: a file taken along into one space, which a move copies once
// however many of its pages, and links, show it.
type copyKey struct {
	src string
	to  place.Place
}

// takesUploads: a page moving from one place to another takes the uploads
// it shows along: two places of different people (not two private spaces
// of one user, whose files their user alone sees wherever they stay: Place.SamePeople),
// both keeping uploads (no one's keeps none: its files stay, seen by no
// more people than before).
func takesUploads(from, to place.Place) bool {
	_, fromKeeps := from.Uploads()
	_, toKeeps := to.Uploads()
	return !from.SamePeople(to) && fromKeeps && toKeeps
}

// UploadsRefused: why the pages moved (a slug and its new one) can't take
// the uploads they show along (planUploads), nil when they can. Asked by
// the moves' checks beside MovePullsRefused and by a space's end, so that
// such a move is refused before its question is asked, and again by the
// move's write (moveWithLinks) before anything is written, for every door.
func (cn *Content) UploadsRefused(moved map[string]string) error {
	_, err := cn.PlanUploads(moved)
	return err
}

// ownHost: the host of the wiki's address as its users' browsers know it
// (base-url), lower case; "" when it isn't set.
func (cn *Content) ownHost() string {
	u, err := url.Parse(cn.Settings().BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// planUploads: what the pages moved (a slug and its new one) take along of
// the uploads they show, outside code (uploadRefs): each file kept in the
// space a page leaves (a user's, a made space's, the main space's _assets/;
// from a private space, any of its user's: uploadLinks) is copied into the uploads of the space it enters, once for the whole
// move, a name taken there by a different file getting a number (-2, -3
// …). Nothing for a move within one space or from or into no one's
// (takesUploads); a link to a file of any other space, or to a name no
// file of the space has, stays as it is. No file's bytes are held: a file
// there under the same name and size is compared a piece at a time. err
// refuses the move: what is in the way where a copy goes, or a file of the
// space it leaves that can't be opened (uploadCopyOf), named in a space
// whoever moves the page writes in.
func (cn *Content) PlanUploads(moved map[string]string) (UploadPlan, error) {
	plan := UploadPlan{names: map[string]map[string]string{}, host: cn.ownHost(), synced: cn.Cfg.Sync, files: cn.FileStore()}
	chosen, claimed := map[copyKey]string{}, map[string]bool{}
	for _, slug := range tasksyntax.SortedKeys(moved) {
		from, to := cn.PlaceOf(slug), cn.PlaceOf(moved[slug])
		if !takesUploads(from, to) {
			continue
		}
		text, err := cn.readPage(context.Background(), slug)
		if errors.Is(err, storage.ErrNotExist) {
			continue // no page to move: nothing of it to carry
		} else if err != nil {
			return UploadPlan{}, err // its links unknown: copies it may need not made
		}
		for _, u := range cn.uploadLinks(text, from, plan.host) {
			src, err := cn.uploadSource(slug, u)
			if err != nil {
				return UploadPlan{}, err
			} else if src == nil {
				continue // no upload of the space's: a name no file has
			}
			key := copyKey{src.Rel, to}
			name, done := chosen[key]
			if !done {
				c, err := cn.uploadCopyOf(slug, to, u.file, *src, claimed)
				if err != nil {
					return UploadPlan{}, err
				}
				name, chosen[key], claimed[c.dest] = filepath.Base(c.dest), filepath.Base(c.dest), true
				plan.Copies = append(plan.Copies, c)
			}
			if plan.names[slug] == nil {
				plan.names[slug] = map[string]string{}
			}
			plan.names[slug][u.folder+"/"+u.file] = name
		}
	}
	return plan, nil
}

// uploadSource: the file of the space's uploads the link u of the page
// slug names, as the store has it (Files.Stat); nil where no file of the
// space's has that name (UploadPath refuses it, or it isn't there). Any
// other error, what the store couldn't look at (an unreadable folder, a
// link on the way, a folder at its name), refuses the move
// (msgMoveUploadUnreadable): never "not an upload", which would move the
// page with a link to a file its new readers can't open.
func (cn *Content) uploadSource(slug string, u shownUpload) (*storage.FileInfo, error) {
	rel, ok := cn.UploadPath(u.place, u.file)
	if !ok {
		return nil, nil
	}
	st, err := cn.FileStore().Stat(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return nil, nil
	case err != nil:
		oplog.Logf("a move of %s can't look at %s: %v", slug, rel, err)
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadUnreadable, slug, rel)
	}
	return &st, nil
}

// shownUpload: a file of a place's uploads a page links to (uploadLinks):
// the place's folder as the link's address names it, the place, the file.
type shownUpload struct {
	folder string
	place  place.Place
	file   string
}

// uploadLinks: the files that text links to (uploadRefs; host: the wiki's
// own), outside code, each once, in the order they come, of the uploads of
// the place from or of a place with the same people (Place.SamePeople: a
// private space's page shows its user's personal uploads, as an adopted
// folder's pages do, and those of their other private spaces).
func (cn *Content) uploadLinks(text string, from place.Place, host string) []shownUpload {
	masked, _ := mdtext.MaskCode(text)
	var files []shownUpload
	for _, r := range UploadRefs(masked, host) {
		p, _ := cn.AddressedPlace(r.Folder)
		u := shownUpload{r.Folder, p, r.File}
		if p.SamePeople(from) && !slices.Contains(files, u) {
			files = append(files, u)
		}
	}
	return files
}

// uploadRef: a link to an upload in a page's text (uploadRefs): where its
// address is (start, end: the bytes it spans), the wiki's own address
// before it as written ("" for a path alone), the space's folder
// ("spaces/dev"; "" for the main space's), the file's name, and what
// follows the name (a ?query, a #fragment), kept as it is.
type uploadRef struct {
	start, end         int
	site, Folder, File string
	keep               string
}

// The forms of a link to an upload, beside OwnUploadRE and UploadPath
// (place.go): one in
// angle brackets, its name with spaces ("[Deck](</_assets/My Deck.pdf>)"),
// and the value of an HTML srcset, a list of addresses.
var (
	angleUploadRE = regexp.MustCompile(`<((?:https?://[^\s<>/]+)?/[^<>\n]*_assets/[^<>\n]*)>`)
	srcsetRE      = regexp.MustCompile(`(?i)\ssrcset\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+))`)
	linkAttrRE    = regexp.MustCompile(`(?i)\s(?:src|href|poster)=$`)
)

// uploadRefs: the links to uploads in masked (a page's text, code masked),
// in the order they come: every form the wiki serves as a link to an
// upload, a path from the wiki's top or the wiki's own address before it
// (host): a markdown link's or image's target, bare or in angle brackets,
// with spaces in the name or percent-encoded (EncodeUploadLinks), with a
// title, a ?query or a #fragment after it; a reference's definition; an
// HTML attribute's value, quoted or not, each address of a srcset; an
// autolink and an address written out. Another site's address is none,
// nor a path that only ends in one ("?to=/_assets/a.png").
func UploadRefs(masked, host string) []uploadRef {
	var refs []uploadRef
	taken := func(start, end int) bool {
		return slices.ContainsFunc(refs, func(r uploadRef) bool { return start < r.end && r.start < end })
	}
	add := func(start, end int, target string) {
		if r, ok := parseUploadRef(target, host); ok && !taken(start, end) {
			r.start, r.end = start, end
			refs = append(refs, r)
		}
	}
	for _, m := range angleUploadRE.FindAllStringSubmatchIndex(masked, -1) {
		add(m[2], m[3], masked[m[2]:m[3]])
	}
	for _, m := range place.SpacedUploadRE.FindAllStringSubmatchIndex(masked, -1) {
		if t := masked[m[4]:m[5]]; strings.Contains(t, " ") {
			add(m[4], m[5], t)
		}
	}
	for _, m := range srcsetRE.FindAllStringSubmatchIndex(masked, -1) {
		for g := 2; g < 8; g += 2 {
			if m[g] >= 0 {
				srcsetRefs(masked, m[g], m[g+1], add)
			}
		}
	}
	for _, m := range place.OwnUploadRE.FindAllStringIndex(masked, -1) {
		if opensLink(masked, m[0]) && (m[1] == len(masked) || masked[m[1]] != '/') {
			add(m[0], m[1], masked[m[0]:m[1]])
		}
	}
	slices.SortFunc(refs, func(a, b uploadRef) int { return a.start - b.start })
	return refs
}

// srcsetRefs: each address in a srcset's value (masked[start:end]),
// addresses and their sizes split by commas, given to add.
func srcsetRefs(masked string, start, end int, add func(start, end int, target string)) {
	for i := start; i < end; {
		j := strings.IndexByte(masked[i:end], ',')
		if j < 0 {
			j = end - i
		}
		part := masked[i : i+j]
		lead := len(part) - len(strings.TrimLeft(part, " \t\n"))
		addr := strings.Fields(part[lead:])
		if len(addr) > 0 {
			add(i+lead, i+lead+len(addr[0]), addr[0])
		}
		i += j + 1
	}
}

// opensLink: what comes before masked[i] starts a link's target of the
// wiki's own: a line's start, a space, '(', a quote, '<', or an HTML
// attribute that is a link's, unquoted (src=, href=, poster=); never part
// of another address ("?to=", "[::1]", "#").
func opensLink(masked string, i int) bool {
	if i == 0 {
		return true
	}
	switch masked[i-1] {
	case ' ', '\t', '\n', '\r', '(', '"', '\'', '<':
		return true
	case '=':
		return linkAttrRE.MatchString(masked[max(0, i-8):i])
	}
	return false
}

// parseUploadRef: target, an address as a page writes it, as a link to an
// upload: the wiki's own address before it kept (host; another site's is
// none), the space's folder, the file (percent-encoding read) and what
// follows its name. ok false for anything else.
func parseUploadRef(target, host string) (uploadRef, bool) {
	var r uploadRef
	if i := strings.Index(target, "://"); i >= 0 {
		scheme, rest := strings.ToLower(target[:i]), target[i+3:]
		j := strings.IndexByte(rest, '/')
		if host == "" || scheme != "http" && scheme != "https" || j < 0 || !strings.EqualFold(rest[:j], host) {
			return uploadRef{}, false
		}
		r.site, target = target[:i+3+j], rest[j:]
	}
	folder, name, ok := place.UploadPath(target)
	if !ok {
		return uploadRef{}, false
	}
	r.Folder = folder
	if k := strings.IndexAny(name, "?#"); k >= 0 {
		name, r.keep = name[:k], name[k:]
	}
	if strings.ContainsRune(name, '/') {
		return uploadRef{}, false
	}
	if plain, err := url.PathUnescape(name); err == nil {
		name = plain // the name percent-encoded (UploadURL)
	}
	r.File = name
	return r, name != ""
}

// uploadCopyOf: where the copy of file (src, as the store has it) of the
// space a page leaves goes when the page slug takes it into to's: file's
// own name in to's uploads, or with a number where a different file has it
// or another copy of the move goes (claimed). err names what stops it:
// something in the way (no folder where the uploads' folder is, no file
// under a file's name, a link on the way: writableUploadPath), or a file
// that couldn't be compared with src (src unreadable).
func (cn *Content) uploadCopyOf(slug string, to place.Place, file string, src storage.FileInfo, claimed map[string]bool) (uploadCopy, error) {
	folder, _ := to.Uploads()
	if fst, e := os.Lstat(filepath.Join(cn.WikiRoot(), filepath.FromSlash(folder))); e == nil && !fst.IsDir() {
		return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, slug, folder)
	}
	base, ext := file, ""
	if i := strings.LastIndex(base, "."); i > 0 {
		base, ext = base[:i], base[i:]
	}
	files := cn.FileStore()
	for n := 1; ; n++ {
		name := file
		if n > 1 {
			name = base + "-" + strconv.Itoa(n) + ext
		}
		c := uploadCopy{page: slug, Src: src.Rel, Rel: pagefiles.UploadRel(to, name)}
		dest, have, err := cn.writableUploadPath(to, name)
		if err != nil {
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, slug, c.Rel)
		}
		c.dest = dest
		if claimed[dest] {
			continue
		}
		if have == nil {
			return c, nil
		}
		if have.Size != src.Size {
			continue
		}
		same, err := sameUploadBytes(files, src.Rel, have.Rel)
		if err != nil {
			oplog.Logf("a move of %s can't compare %s with %s: %v", slug, src.Rel, have.Rel, err)
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadUnreadable, slug, src.Rel)
		}
		if same {
			c.There = true
			return c, nil
		}
	}
}

// sameUploadBytes: the files a and b (rels) hold the same bytes, each read
// through the store (files) a piece at a time, none held whole; an error
// where either can't be read, never "different" nor "the same" then.
func sameUploadBytes(files storage.Files, a, b string) (bool, error) {
	ctx := context.Background()
	fa, err := files.Open(ctx, a)
	if err != nil {
		return false, err
	}
	defer func() { _ = fa.Close() }()
	fb, err := files.Open(ctx, b)
	if err != nil {
		return false, err
	}
	defer func() { _ = fb.Close() }()
	if fa.Info().Size != fb.Info().Size {
		return false, nil
	}
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		for _, err := range []error{errA, errB} {
			if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
				return false, err
			}
		}
		if errA != nil || errB != nil {
			return errA != nil && errB != nil, nil
		}
	}
}

// takenText: text, the page oldSlug's as it moves into the place
// to, with its links to the files it takes along (plan) pointing at their
// copies, the wiki's address before one and what follows its name kept;
// the rest as it was, code too.
func TakenText(plan UploadPlan, oldSlug string, to place.Place, text string) string {
	names := plan.names[oldSlug]
	if len(names) == 0 {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	var b strings.Builder
	at := 0
	for _, r := range UploadRefs(masked, plan.host) {
		name, ok := names[r.Folder+"/"+r.File]
		if !ok {
			continue
		}
		b.WriteString(masked[at:r.start])
		b.WriteString(r.site + pagefiles.UploadURL(to, name) + r.keep)
		at = r.end
	}
	b.WriteString(masked[at:])
	return mdtext.UnmaskCode(b.String(), stash)
}

// stagingPrefix: what begins the name of a copy a move has written and not
// yet put in place (stagedCopies): a dot file, which is no upload's name
// (UploadNamed), so nothing serves it while the move may still stop, and
// a start takes away what a move cut off left (DropStagedCopies).
const StagingPrefix = ".moving-"

// stagedCopies: the copies a move wrote (shareUploads), each under a name
// nothing serves (stagingPrefix) and where it goes, and the folders made
// for them, the deepest first.
type stagedCopies struct {
	files [][2]string
	made  []string
}

// drop takes away what the move made for its copies: the staged files,
// then the folders it made (each only when nothing else is in it), never
// what was there.
func (s stagedCopies) drop() {
	for _, f := range s.files {
		_ = os.Remove(f[0])
	}
	for _, d := range s.made {
		_ = os.Remove(d)
	}
}

// place puts each staged copy where it goes, once the move is made: a
// link to it under its name, then the staged name taken away, so a file
// that came there meanwhile is never written over (said in the log, and
// that copy missing). Returns the copies in place, for the move's commit.
func (s stagedCopies) Place() []string {
	var placed []string
	for _, f := range s.files {
		if err := os.Link(f[0], f[1]); err != nil {
			oplog.Logf("a moved page's copy %s can't be put in place: %v", f[1], err)
		} else {
			placed = append(placed, f[1])
		}
		_ = os.Remove(f[0])
	}
	return placed
}

// shareUploads writes the copies a move takes along (planUploads), before
// the move writes anything else (moveWithLinks, which holds the uploads'
// lock from here till they are in place), each streamed from its file,
// none held whole, under a name nothing serves until the move is made
// (stagedCopies). Where a copy goes is asked again first: a file that
// came there since the plan (an upload) refuses the move, nothing written,
// as one in the way does. One that fails (a full disk) stops the move:
// what it wrote is taken away again (drop), and the mover is told which
// copy failed, as the space it goes to names it; the cause goes to the log.
func ShareUploads(plan UploadPlan) (stagedCopies, error) {
	for _, c := range plan.Copies {
		if !c.stillAsPlanned(plan.files) {
			return stagedCopies{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, c.page, c.Rel)
		}
	}
	var s stagedCopies
	for _, c := range plan.Copies {
		if c.There {
			continue
		}
		dir := filepath.Dir(c.dest)
		staged := filepath.Join(dir, StagingPrefix+filepath.Base(c.dest))
		made, err := makeFolders(dir)
		s.made = append(made, s.made...)
		if err == nil {
			_ = os.Remove(staged) // one a move cut off left
			err = copyUpload(plan.files, c.Src, staged, plan.synced)
		}
		if err != nil {
			s.drop()
			oplog.Logf("a move of %s takes %s along: %v", c.page, c.Rel, err)
			return stagedCopies{}, pagefiles.WriteFailed(msgMoveUploadNotWritten.With(c.page, c.Rel).String(), errors.New("see Zonewiki's log"))
		}
		s.files = append(s.files, [2]string{staged, c.dest})
	}
	return s, nil
}

// stillAsPlanned: where the copy goes is as planUploads found it, as the
// store (files) has it: no file there, or one of the same bytes (there).
// Anything it can't look at or read is no.
func (c uploadCopy) stillAsPlanned(files storage.Files) bool {
	_, err := files.Stat(context.Background(), c.Rel)
	if !c.There {
		return errors.Is(err, storage.ErrNotExist)
	}
	same, err := sameUploadBytes(files, c.Src, c.Rel)
	return err == nil && same
}

// makeFolders makes the folder dir and those on the way to it that
// aren't there: returns those it made, the deepest first.
func makeFolders(dir string) ([]string, error) {
	var missing []string
	for d := dir; !pagefiles.IsDir(d); d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || filepath.Dir(d) == d {
			break // something that is no folder: MkdirAll says so
		}
		missing = append(missing, d)
	}
	return missing, os.MkdirAll(dir, 0o777)
}

// copyUpload copies the file src (a rel, read through the store: files)
// to dest, a file that isn't there yet, streamed, whole before dest is
// named, its bytes on disk first when synced (atomicfile.CreateFrom); one
// that fails leaves no file.
func copyUpload(files storage.Files, src, dest string, synced bool) error {
	in, err := files.Open(context.Background(), src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	_, err = atomicfile.CreateFrom(dest, in, synced)
	return err
}

// DropStagedCopies: at start, the copies a move wrote and didn't put in
// place (stagingPrefix: cut off by a kill or a crash, a move that never
// was made) are taken away from every uploads' folder, each said in the
// log; they were never served nor committed (the temp files of uploads'
// writes a kill cut off: SweepAtStart).
func (cn *Content) DropStagedCopies() {
	for _, glob := range place.UploadFolderGlobs() {
		dirs, _ := filepath.Glob(filepath.Join(cn.Cfg.Data, filepath.FromSlash(glob)))
		for _, dir := range dirs {
			staged, _ := filepath.Glob(filepath.Join(dir, StagingPrefix+"*"))
			for _, f := range staged {
				if err := os.Remove(f); err == nil {
					oplog.Logf("took away %s, a moved page's copy its move left unplaced", f)
				}
			}
		}
	}
}

// untracked: those of paths (in the wiki's folder) git doesn't track, by
// the store's TrackedFiles when there are any; all of them where the wiki
// has no history (no .git, folder or gitdir file: history.HasGitDir), none
// where it has one git can't be asked about (not on PATH, an error), said
// in the log (SweepAtStart).
func (cn *Content) untracked(paths []string) []string {
	if len(paths) == 0 {
		return paths
	}
	has, err := history.HasGitDir(cn.Cfg.Data)
	if err == nil && !has {
		return paths
	}
	if err == nil && !cn.Cfg.GitEnabled {
		err = errors.New("git isn't on PATH")
	}
	if err != nil {
		oplog.Logf("git can't say whether it tracks %d temp-like files (%v): all are left", len(paths), err)
		return nil
	}
	rels := make([]string, len(paths))
	for i, p := range paths {
		rel, _ := filepath.Rel(cn.Cfg.Data, p)
		rels[i] = filepath.ToSlash(rel)
	}
	tracked, err := cn.TrackedFiles(rels)
	if err != nil {
		oplog.Logf("git can't say whether it tracks %d temp-like files (%v): all are left", len(paths), err)
		return nil
	}
	var left []string
	for i, p := range paths {
		if !tracked[rels[i]] {
			left = append(left, p)
		}
	}
	return left
}
