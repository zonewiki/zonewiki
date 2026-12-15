package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"

	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// The files of a vault: a picture with CR LF and NUL in it, which must
// arrive byte for byte, and a PDF.
var moveVaultFiles = fstest.MapFS{
	"My Vault/attachments/pic.png": {Data: []byte("\x89PNG\r\n\x1a\n\x00\x01\r\nend")},
	"My Vault/deck.pdf":            {Data: []byte("%PDF-1.4\n")},
}

// moveVaultPlan: a plan as the converter makes one, into folder, its files'
// names given in place's uploads.
func moveVaultPlan(folder string) *mdimport.Plan {
	return &mdimport.Plan{
		Pages: []mdimport.Page{
			{Slug: folder + "/garden", Text: "# Garden\n\n![pic](/_assets/pic.png)\n"},
			{Slug: folder + "/deep/notes", Text: "# Notes\n\n[deck](/_assets/deck.pdf)\n"},
		},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n- [[" + folder + "/deep/notes]]\n"},
		Files: []mdimport.File{{Src: "My Vault/attachments/pic.png", Name: "pic.png"}, {Src: "My Vault/deck.pdf", Name: "deck.pdf"}},
	}
}

func moveDataFile(t *testing.T, cn *Content, rel string) (string, bool) {
	t.Helper()
	if store.OpenStore != nil {
		return storeRead(cn, rel) // a page through its pages, a file through its files
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b), err == nil
}

// An import is one commit: its pages, the folder's index, the files byte
// for byte and a line on the home page that links the index; what the
// home held that was never in git is committed first, by its own commit.
// Undo takes it all back (the line off the home, which keeps the text
// kept first), and undoing that brings it all back.
func TestImportOpIsOneCommitAndUndoesWhole(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	// An auto-save never committed; on a store that keeps no text outside
	// its versions, an edit by hand: none to keep first.
	storeByHand(t, cn, "index.md", storeText("# Home\n\nWelcome.\n\n- [[garden]]\n"))
	freshUsage(t, cn)
	before := usedKnown(t, cn, false)

	kept, err := cn.ImportOp(access.AsUser("alice"), "my-vault", moveVaultPlan("my-vault"), moveVaultFiles, "My Vault", " (test)")
	if wantKept := map[bool]int{true: 1, false: 0}[store.OpenStore == nil]; err != nil || kept != wantKept {
		t.Fatalf("kept %d, %v", kept, err)
	}
	msg, files := moveHeadCommit(t, cn)
	want := []string{"_assets/deck.pdf", "_assets/pic.png", "index.md", "my-vault/deep/notes.md", "my-vault/garden.md", "my-vault/index.md"}
	if msg != "Import 2 pages and 2 files from My Vault (test)" || !slices.Equal(files, want) {
		t.Errorf("the commit: %q %v, want %v", msg, files, want)
	}
	if store.OpenStore == nil {
		if r := cn.RunGit("log", "-1", "--format=%s", "HEAD~1"); strings.TrimSpace(r.Stdout) != "Save index" {
			t.Errorf("text kept first: %q", r.Stdout)
		}
	}
	home := "# Home\n\nWelcome.\n\n- [[garden]]\n- [[my-vault/index|My Vault]]\n"
	for rel, text := range map[string]string{
		"index.md": home, "my-vault/garden.md": moveVaultPlan("my-vault").Pages[0].Text,
		"_assets/pic.png": string(moveVaultFiles["My Vault/attachments/pic.png"].Data), "_assets/deck.pdf": "%PDF-1.4\n",
	} {
		if got, _ := moveDataFile(t, cn, rel); got != text {
			t.Errorf("%s: %q, want %q", rel, got, text)
		}
	}
	if store.OpenStore == nil {
		if b, ok := cn.GitBlob("HEAD", "_assets/pic.png"); !ok || string(b) != string(moveVaultFiles["My Vault/attachments/pic.png"].Data) {
			t.Errorf("the picture in git: %q", b)
		}
	}
	var size int64
	for _, p := range moveVaultPlan("my-vault").Pages {
		size += int64(len(p.Text))
	}
	size += int64(len(moveVaultPlan("my-vault").Index.Text) + len(moveVaultFiles["My Vault/attachments/pic.png"].Data) + len("%PDF-1.4\n"))
	if got := usedKnown(t, cn, false); got != before+size {
		t.Errorf("usage %d, want %d", got, before+size)
	}

	// Undo: pages and files gone, the home as before the import.
	u, err := cn.UndoChangesOp(access.AsUser("alice"), []string{storeHead(t, cn)}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Gone) != 3 || len(u.FilesGone) != 2 || !slices.Equal(u.Back, []string{"index"}) {
		t.Errorf("undone: %+v", u)
	}
	for _, rel := range []string{"my-vault/index.md", "my-vault/garden.md", "my-vault/deep/notes.md", "_assets/pic.png", "_assets/deck.pdf"} {
		if _, there := moveDataFile(t, cn, rel); there {
			t.Errorf("%s is still there", rel)
		}
	}
	if got, _ := moveDataFile(t, cn, "index.md"); got != "# Home\n\nWelcome.\n\n- [[garden]]\n" {
		t.Errorf("the home after the undo: %q", got)
	}

	// And the undo undone: all back.
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{storeHead(t, cn)}, "", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := moveDataFile(t, cn, "_assets/pic.png"); got != string(moveVaultFiles["My Vault/attachments/pic.png"].Data) {
		t.Errorf("the picture back: %q", got)
	}
	if got, _ := moveDataFile(t, cn, "index.md"); got != home {
		t.Errorf("the home back: %q", got)
	}
	if got, _ := moveDataFile(t, cn, "my-vault/deep/notes.md"); got != moveVaultPlan("my-vault").Pages[1].Text {
		t.Errorf("a page back: %q", got)
	}
}

// Into a private folder or a group's: the files go to that place's
// uploads and the line to its home, which is made first, in its own
// commit, when it isn't there yet (so the import's undo never deletes a
// home). Without files the message names only pages.
func TestImportOpIntoAPlace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	plan := moveVaultPlan("spaces/~/alice/vault")
	if _, err := cn.ImportOp(access.AsUser("alice"), "spaces/~/alice/vault", plan, moveVaultFiles, "", ""); err != nil {
		t.Fatal(err)
	}
	msg, files := moveHeadCommit(t, cn)
	if msg != "Import 2 pages and 2 files from vault" || !slices.Contains(files, "spaces/~/alice/_assets/pic.png") || !slices.Contains(files, "spaces/~/alice/index.md") {
		t.Errorf("the commit: %q %v", msg, files)
	}
	if got := x2Before(t, cn); got != "Create spaces/~/alice/index" {
		t.Errorf("the home made first: %q", got)
	}
	if got, _ := moveDataFile(t, cn, "spaces/~/alice/index.md"); got != access.PrivateHomeText+"- [[spaces/~/alice/vault/index|vault]]\n" {
		t.Errorf("the private home: %q", got)
	}
	if _, err := cn.UndoChangesOp(access.AsUser("alice"), []string{storeHead(t, cn)}, "", nil); err != nil {
		t.Errorf("the import's undo: %v", err)
	}
	if got, _ := moveDataFile(t, cn, "spaces/~/alice/index.md"); got != access.PrivateHomeText {
		t.Errorf("the private home after the undo: %q", got)
	}

	plan = moveVaultPlan("spaces/dev/notes")
	plan.Files = nil
	if _, err := cn.ImportOp(access.AsUser("alice"), "spaces/dev/notes", plan, moveVaultFiles, "Notes", ""); err != nil {
		t.Fatal(err)
	}
	if msg, _ := moveHeadCommit(t, cn); msg != "Import 2 pages from Notes" {
		t.Errorf("the commit: %q", msg)
	}
	if got, _ := moveDataFile(t, cn, "spaces/dev/index.md"); got != access.GroupHomeText("dev")+"- [[spaces/dev/notes/index|Notes]]\n" {
		t.Errorf("the group's home: %q", got)
	}
}

// An import refused leaves the wiki and git as they were: no page, no
// file (nor the uploads' folder made for them), no commit; files written
// for pages that WritePagesOp then refuses are removed again.
func TestImportOpIsRefusedWhole(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	commitPage(t, cn, "taken/a.md", "bob", "Update taken/a")
	writePageSaying(t, cn, "_assets/pic.png", "an upload of bob's")
	if err := storeCommit(t, cn, "bob", "Upload pic.png", filepath.Join(cn.Cfg.Data, "_assets", "pic.png")); err != nil {
		t.Fatal(err)
	}
	head := storeHead(t, cn)
	status := cn.RunGit("status", "--porcelain", "--untracked-files=all").Stdout
	pic, _ := moveDataFile(t, cn, "_assets/pic.png")

	vault := func(f func(p *mdimport.Plan)) *mdimport.Plan {
		p := moveVaultPlan("fresh")
		p.Files[0].Name = "picture.png"
		if f != nil {
			f(p)
		}
		return p
	}
	full := func(on bool) {
		s := *cn.Settings()
		s.StorageMax = 0
		if on {
			freshUsage(t, cn)
			s.StorageMax = usedKnown(t, cn, true) + 20
		}
		cn.Current.Store(&s)
	}
	for _, c := range []struct {
		name   string
		user   string
		folder string
		plan   *mdimport.Plan
		full   bool
		kind   refusal.Refusal
	}{
		{"an existing folder", "alice", "taken", vault(nil), false, refusal.RefusedExists},
		{"another user's private folder", "alice", "spaces/~/bob/notes", vault(nil), false, refusal.RefusedNotFound},
		{"a group's the asker isn't in", "bob", "spaces/dev/notes", vault(nil), false, refusal.RefusedNotFound},
		{"a place's own folder", "alice", "spaces/dev", vault(nil), false, refusal.RefusedInvalid},
		{"a viewer", "vera", "fresh", vault(nil), false, refusal.RefusedReadOnly},
		{"a full wiki", "alice", "fresh", vault(nil), true, refusal.RefusedFull},
		{"an upload's name taken meanwhile", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Files[0].Name = "pic.png" }), false, refusal.RefusedExists},
		{"a file named twice", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Files[1].Name = "Picture.png" }), false, refusal.RefusedInvalid},
		{"a source that isn't there", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Files[1].Src = "My Vault/gone.pdf" }), false, refusal.RefusedInvalid},
		{"a page outside the folder", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "elsewhere" }), false, refusal.RefusedInvalid},
		{"an index outside the folder", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Index.Slug = "fresh-index" }), false, refusal.RefusedInvalid},
		// Refused by WritePagesOp after the files are written: they go again.
		{"a page in a hidden folder", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "fresh/_x/notes" }), false, refusal.RefusedInvalid},
		{"a page named twice", "alice", "fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "fresh/garden" }), false, refusal.RefusedInvalid},
	} {
		full(c.full)
		_, err := cn.ImportOp(access.AsUser(c.user), c.folder, c.plan, moveVaultFiles, "", "")
		full(false)
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != c.kind {
			t.Errorf("%s: %v, want a refusal of kind %v", c.name, err, c.kind)
		}
		if now := storeHead(t, cn); now != head {
			t.Errorf("%s: committed", c.name)
		}
		if now := cn.RunGit("status", "--porcelain", "--untracked-files=all").Stdout; now != status {
			t.Errorf("%s: left %q", c.name, now)
		}
		if got, _ := moveDataFile(t, cn, "_assets/pic.png"); got != pic {
			t.Errorf("%s: bob's upload overwritten", c.name)
		}
		for _, dir := range []string{"fresh", "spaces/~/bob/notes", "spaces/dev"} {
			if pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(dir))) {
				t.Errorf("%s: %s made", c.name, dir)
			}
		}
		if left := x2Under(t, cn, "fresh/", "spaces/~/bob/notes/", "spaces/dev/"); len(left) > 0 {
			t.Errorf("%s: %v landed", c.name, left)
		}
	}
	// The uploads' folder of a place, made for files that then went again,
	// goes too (the group's home, made first as a visit makes it, stays).
	p := moveVaultPlan("spaces/dev/x")
	p.Pages[1].Slug = "spaces/dev/x/_y/notes"
	if _, err := cn.ImportOp(access.AsUser("alice"), "spaces/dev/x", p, moveVaultFiles, "", ""); err == nil {
		t.Error("a page in a hidden folder of a group's: imported")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "spaces", "dev", "_assets")) {
		t.Error("the group's uploads folder was left")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "spaces", "dev", "x")) {
		t.Error("the group's folder was written")
	}
	if left := x2Under(t, cn, "spaces/dev/_assets/", "spaces/dev/x/"); len(left) > 0 {
		t.Errorf("%v landed", left)
	}
}

// importOptions checks the folder as the import does, and gives the
// converter the server's rules: a file's name free in the place's uploads
// and not given twice in one import, numbered otherwise; the link to it
// the place's, percent-encoded; a page's part as a slug takes it.
func TestImportOptions(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	writePageSaying(t, cn, "spaces/~/alice/_assets/pic.png", "there")
	storeMirror(t, cn, "spaces/~/alice/_assets/pic.png")
	if _, err := cn.ImportOptions(access.AsUser("alice"), "index"); err != nil {
		t.Errorf("a folder of the page index's name: %v", err) // a page, not a folder
	}
	// A folder holding only empty folders (an import undone) clashes with nothing.
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "undone/sub"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ImportOptions(access.AsUser("alice"), "undone"); err != nil {
		t.Errorf("an empty folder: %v", err)
	}
	writePageSaying(t, cn, "undone/sub/note", "x")
	storeMirror(t, cn, "undone/sub/note")
	if _, err := cn.ImportOptions(access.AsUser("alice"), "undone"); err == nil {
		t.Error("a folder with a page in it: no refusal")
	}
	for folder, kind := range map[string]refusal.Refusal{
		"spaces/~/bob/x": refusal.RefusedNotFound, "_hidden/x": refusal.RefusedInvalid, "a//b": refusal.RefusedInvalid, "../x": refusal.RefusedInvalid,
		"spaces/~/alice": refusal.RefusedInvalid, "spaces/~/alice/_assets": refusal.RefusedInvalid,
	} {
		if _, err := cn.ImportOptions(access.AsUser("alice"), folder); err == nil {
			t.Errorf("%s: no refusal", folder)
		} else if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != kind {
			t.Errorf("%s: %v, want %v", folder, err, kind)
		}
	}
	if _, err := cn.ImportOptions(access.AsUser("vera"), "x"); err == nil {
		t.Error("a viewer's import: no refusal")
	}

	o, err := cn.ImportOptions(access.AsUser("alice"), "spaces/~/alice/vault")
	if err != nil {
		t.Fatal(err)
	}
	if o.Folder != "spaces/~/alice/vault" || o.PagePart("a:b") || !o.PagePart("notes") {
		t.Errorf("folder %q, page parts", o.Folder)
	}
	if o.NoteRefused("agents") == "" || o.NoteRefused("claude") == "" || o.NoteRefused("notes") != "" {
		t.Error("a note named as a folder's guide isn't refused, or another is")
	}
	for _, c := range [][2]string{
		{"pic.png", "pic-2.png"},     // there in alice's uploads
		{"sub/pic.png", "pic-3.png"}, // its base name, given once already
		{"PIC-3.png", "PIC-3-2.png"}, // given, in another case
		{"My Deck (v2).pdf", "My Deck (v2).pdf"},
		{".hidden", ""},
		{"", ""},
	} {
		if got, _ := o.FileName(c[0]); got != c[1] {
			t.Errorf("FileName(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if got := o.FileURL("My Deck (v2).pdf"); got != "/spaces/~alice/_assets/My%20Deck%20%28v2%29.pdf" {
		t.Errorf("FileURL: %q", got)
	}
	shared, err := cn.ImportOptions(access.AsUser("bob"), "vault")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := shared.FileName("pic.png"); got != "pic.png" {
		t.Errorf("a shared import's name: %q", got) // alice's private picture is no clash
	}
	if got := shared.FileURL("pic.png"); got != "/_assets/pic.png" {
		t.Errorf("a shared import's URL: %q", got)
	}
}

func TestWithLine(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"":                    "- L\n",
		"# Home\n\n":          "# Home\n\n- L\n",
		"# Home":              "# Home\n\n- L\n",
		"# Home\n\nText.\n":   "# Home\n\nText.\n\n- L\n",
		"# Home\n\n- a\n":     "# Home\n\n- a\n- L\n",
		"# Home\n\n- a\n\n\n": "# Home\n\n- a\n\n\n- L\n",
	} {
		if got := pages.WithLineAdded(text, "- L"); got != want {
			t.Errorf("WithLineAdded(%q) = %q, want %q", text, got, want)
		}
	}
	if got := pages.ImportLine("a/my-vault", "a/my-vault/index", "My [Vault] | x\n"); got != "- [[a/my-vault/index|My Vault  x]]" {
		t.Errorf("importLine: %q", got)
	}
	if got := pages.ImportLine("a/my-vault", "a/my-vault/index", ""); got != "- [[a/my-vault/index|my-vault]]" {
		t.Errorf("importLine without a name: %q", got)
	}
}
