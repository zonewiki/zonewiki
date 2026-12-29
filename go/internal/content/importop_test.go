package content

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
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
	accesstest.ByHand(t, cn.Access, "main/index.md", plaintest.TextPtr("# Home\n\nWelcome.\n\n- [[garden]]\n"))
	accesstest.ForgetUsage(t, cn.Access)
	before := accesstest.UsedBytes(t, cn.Access, false)

	ph := sharedtest.HoldPages(t, cn)
	kept, err := cn.ImportOp(ph, access.AsUser("alice"), "main/my-vault", moveVaultPlan("main/my-vault"), moveVaultFiles, "My Vault", " (test)")
	if wantKept := map[bool]int{true: 1, false: 0}[!storetest.KeptWhole()]; err != nil || kept != wantKept {
		t.Fatalf("kept %d, %v", kept, err)
	}
	msg, files := moveHeadCommit(t, cn)
	want := []string{layouttest.Uploads(layouttest.Main, "deck.pdf"), layouttest.Uploads(layouttest.Main, "pic.png"), "main/index.md", "main/my-vault/deep/notes.md", "main/my-vault/garden.md", "main/my-vault/index.md"}
	if msg != "Import 2 pages and 2 files from My Vault (test)" || !slices.Equal(files, want) {
		t.Errorf("the commit: %q %v, want %v", msg, files, want)
	}
	if !storetest.KeptWhole() {
		if r := storetest.GitIn(t, cn.Store, "main", "log", "-1", "--format=%s", "HEAD~1"); strings.TrimSpace(r.Stdout) != "Save main/index" {
			t.Errorf("text kept first: %q", r.Stdout)
		}
	}
	home := "# Home\n\nWelcome.\n\n- [[garden]]\n- [[my-vault/index|My Vault]]\n"
	for rel, text := range map[string]string{
		"main/index.md": home, "main/my-vault/garden.md": moveVaultPlan("main/my-vault").Pages[0].Text,
		layouttest.Uploads(layouttest.Main, "pic.png"): string(moveVaultFiles["My Vault/attachments/pic.png"].Data), layouttest.Uploads(layouttest.Main, "deck.pdf"): "%PDF-1.4\n",
	} {
		if got, _ := accesstest.DataFile(t, cn.Access, rel); got != text {
			t.Errorf("%s: %q, want %q", rel, got, text)
		}
	}
	if !storetest.KeptWhole() {
		pic := layouttest.Uploads(layouttest.Main, "pic.png")
		_, h, err := cn.HistoryOfRel(pic)
		if err != nil {
			t.Fatal(err)
		}
		f, err := h.OpenAt(context.Background(), storage.Version(accesstest.Head(t, cn.Access)), pic)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(b) != string(moveVaultFiles["My Vault/attachments/pic.png"].Data) {
			t.Errorf("the picture in git: %q %v", b, err)
		}
	}
	var size int64
	for _, p := range moveVaultPlan("main/my-vault").Pages {
		size += int64(len(p.Text))
	}
	size += int64(len(moveVaultPlan("main/my-vault").Index.Text) + len(moveVaultFiles["My Vault/attachments/pic.png"].Data) + len("%PDF-1.4\n"))
	if got := accesstest.UsedBytes(t, cn.Access, false); got != before+size {
		t.Errorf("usage %d, want %d", got, before+size)
	}

	// Undo: pages and files gone, the home as before the import.
	u, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, accesstest.Head(t, cn.Access)), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Gone) != 3 || len(u.FilesGone) != 2 || !slices.Equal(u.Back, []string{"main/index"}) {
		t.Errorf("undone: %+v", u)
	}
	for _, rel := range []string{"main/my-vault/index.md", "main/my-vault/garden.md", "main/my-vault/deep/notes.md", layouttest.Uploads(layouttest.Main, "pic.png"), layouttest.Uploads(layouttest.Main, "deck.pdf")} {
		if _, there := accesstest.DataFile(t, cn.Access, rel); there {
			t.Errorf("%s is still there", rel)
		}
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != "# Home\n\nWelcome.\n\n- [[garden]]\n" {
		t.Errorf("the home after the undo: %q", got)
	}

	// And the undo undone: all back.
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, accesstest.Head(t, cn.Access)), "", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "pic.png")); got != string(moveVaultFiles["My Vault/attachments/pic.png"].Data) {
		t.Errorf("the picture back: %q", got)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != home {
		t.Errorf("the home back: %q", got)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/my-vault/deep/notes.md"); got != moveVaultPlan("main/my-vault").Pages[1].Text {
		t.Errorf("a page back: %q", got)
	}
}

// importOpBefore: the subject of the version before the last in the
// repository of the store key (x2Before's on the SQLite store, whose one
// history holds every space).
func importOpBefore(t *testing.T, cn *Content, key string) string {
	t.Helper()
	if storetest.KeptWhole() {
		return x2Before(t, cn)
	}
	return strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--format=%s", "HEAD~1").Stdout)
}

// Into a private folder or a group's: the files go to that place's
// uploads and the line to its home, which is made first, in its own
// commit, when it isn't there yet (so the import's undo never deletes a
// home). Without files the message names only pages.
func TestImportOpIntoAPlace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/home", "title = Diary\n") // heads the home the import makes
	plan := moveVaultPlan(layouttest.Own("alice", "vault"))
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), layouttest.Own("alice", "vault"), plan, moveVaultFiles, "", ""); err != nil {
		t.Fatal(err)
	}
	own := layouttest.Own("alice")
	msg, files := moveHeadCommitIn(t, cn, own)
	if msg != "Import 2 pages and 2 files from vault" || !slices.Contains(files, layouttest.Uploads(layouttest.Own("alice"), "pic.png")) || !slices.Contains(files, layouttest.Own("alice", "index.md")) {
		t.Errorf("the commit: %q %v", msg, files)
	}
	if got := importOpBefore(t, cn, own); got != "Create ~/alice/home/index" {
		t.Errorf("the home made first: %q", got)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Own("alice", "index.md")); got != access.PrivateHomeText("Diary")+"- [[vault/index|vault]]\n" {
		t.Errorf("the private home: %q", got)
	}
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, own+"/index.md", storetest.HeadSHA(t, cn.Store, own)), "", nil); err != nil {
		t.Errorf("the import's undo: %v", err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Own("alice", "index.md")); got != access.PrivateHomeText("Diary") {
		t.Errorf("the private home after the undo: %q", got)
	}

	plan = moveVaultPlan(layouttest.Space("dev", "notes"))
	plan.Files = nil
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), layouttest.Space("dev", "notes"), plan, moveVaultFiles, "Notes", ""); err != nil {
		t.Fatal(err)
	}
	if msg, _ := moveHeadCommitIn(t, cn, layouttest.Space("dev")); msg != "Import 2 pages from Notes" {
		t.Errorf("the commit: %q", msg)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Space("dev", "index.md")); got != access.GroupHomeText("dev")+"- [[notes/index|Notes]]\n" {
		t.Errorf("the group's home: %q", got)
	}
}
