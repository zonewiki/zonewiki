package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// An import refused leaves the wiki and git as they were: no page, no
// file (nor the uploads' folder made for them), no commit; files written
// for pages that WritePagesOp then refuses are removed again.
func TestImportOpIsRefusedWhole(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.CommitPage(t, cn.Access, "main/taken/a.md", "bob", "Update taken/a")
	accesstest.WritePageSaying(t, cn.Access, layouttest.Uploads(layouttest.Main, "pic.png"), "an upload of bob's")
	if err := accesstest.Commit(t, cn.Access, "bob", "Upload pic.png", filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "pic.png")); err != nil {
		t.Fatal(err)
	}
	head := accesstest.Head(t, cn.Access)
	status := storetest.GitIn(t, cn.Store, "main", "status", "--porcelain", "--untracked-files=all").Stdout
	pic, _ := accesstest.DataFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "pic.png"))

	vault := func(f func(p *mdimport.Plan)) *mdimport.Plan {
		p := moveVaultPlan("main/fresh")
		p.Files[0].Name = "picture.png"
		if f != nil {
			f(p)
		}
		return p
	}
	dev, err := os.ReadDir(filepath.Join(cn.Cfg.Data, layouttest.Space("dev"))) // its repository alone
	if err != nil {
		t.Fatal(err)
	}
	full := func(on bool) {
		s := *cn.Settings()
		s.StorageMax = 0
		if on {
			accesstest.ForgetUsage(t, cn.Access)
			s.StorageMax = accesstest.UsedBytes(t, cn.Access, true) + 20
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
		{"an existing folder", "alice", "main/taken", vault(nil), false, refusal.RefusedExists},
		{"another user's private folder", "alice", layouttest.Own("bob", "notes"), vault(nil), false, refusal.RefusedNotFound},
		{"a group's the asker isn't in", "bob", layouttest.Space("dev", "notes"), vault(nil), false, refusal.RefusedNotFound},
		{"a place's own folder", "alice", layouttest.Space("dev"), vault(nil), false, refusal.RefusedInvalid},
		{"a viewer", "vera", "main/fresh", vault(nil), false, refusal.RefusedReadOnly},
		{"a full wiki", "alice", "main/fresh", vault(nil), true, refusal.RefusedFull},
		{"an upload's name taken meanwhile", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Files[0].Name = "pic.png" }), false, refusal.RefusedExists},
		{"a file named twice", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Files[1].Name = "Picture.png" }), false, refusal.RefusedInvalid},
		{"a source that isn't there", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Files[1].Src = "My Vault/gone.pdf" }), false, refusal.RefusedInvalid},
		{"a page outside the folder", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "main/elsewhere" }), false, refusal.RefusedInvalid},
		{"an index outside the folder", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Index.Slug = "main/fresh-index" }), false, refusal.RefusedInvalid},
		// Refused by WritePagesOp after the files are written: they go again.
		{"a page in a hidden folder", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "main/fresh/_x/notes" }), false, refusal.RefusedInvalid},
		{"a page named twice", "alice", "main/fresh", vault(func(p *mdimport.Plan) { p.Pages[1].Slug = "main/fresh/garden" }), false, refusal.RefusedInvalid},
	} {
		full(c.full)
		_, err := cn.ImportOp(ph, access.AsUser(c.user), c.folder, c.plan, moveVaultFiles, "", "")
		full(false)
		if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != c.kind {
			t.Errorf("%s: %v, want a refusal of kind %v", c.name, err, c.kind)
		}
		if now := accesstest.Head(t, cn.Access); now != head {
			t.Errorf("%s: committed", c.name)
		}
		if now := storetest.GitIn(t, cn.Store, "main", "status", "--porcelain", "--untracked-files=all").Stdout; now != status {
			t.Errorf("%s: left %q", c.name, now)
		}
		if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "pic.png")); got != pic {
			t.Errorf("%s: bob's upload overwritten", c.name)
		}
		if in, err := os.ReadDir(filepath.Join(cn.Cfg.Data, layouttest.Space("dev"))); err != nil || len(in) != len(dev) {
			t.Errorf("%s: dev holds %v, %v; want it as it was: %v", c.name, in, err, dev)
		}
		for _, dir := range []string{"main/fresh", layouttest.Own("bob", "notes"), layouttest.Space("dev", "notes")} {
			if pagedisk.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(dir))) {
				t.Errorf("%s: %s made", c.name, dir)
			}
		}
		if left := x2Under(t, cn, "main/fresh/", layouttest.Own("bob", "notes")+"/", layouttest.Space("dev")+"/"); len(left) > 0 {
			t.Errorf("%s: %v landed", c.name, left)
		}
	}
	// The uploads' folder of a place, made for files that then went again,
	// goes too (the group's home, made first as a visit makes it, stays).
	p := moveVaultPlan(layouttest.Space("dev", "x"))
	p.Pages[1].Slug = layouttest.Space("dev", "x/_y/notes")
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), layouttest.Space("dev", "x"), p, moveVaultFiles, "", ""); err == nil {
		t.Error("a page in a hidden folder of a group's: imported")
	}
	if pagedisk.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.Space("dev"))))) {
		t.Error("the group's uploads folder was left")
	}
	if pagedisk.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Space("dev", "x")))) {
		t.Error("the group's folder was written")
	}
	if left := x2Under(t, cn, layouttest.Uploads(layouttest.Space("dev"))+"/", layouttest.Space("dev", "x")+"/"); len(left) > 0 {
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
	accesstest.WritePageSaying(t, cn.Access, layouttest.Uploads(layouttest.Own("alice"), "pic.png"), "there")
	accesstest.Mirror(t, cn.Access, layouttest.Uploads(layouttest.Own("alice"), "pic.png"))
	movesHistoryOn(t, cn) // alice's own store, which the file put there by hand is in
	if _, err := cn.ImportOptions(access.AsUser("alice"), "main/index"); err != nil {
		t.Errorf("a folder of the page index's name: %v", err) // a page, not a folder
	}
	// A folder holding only empty folders (an import undone) clashes with nothing.
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "main", "undone", "sub"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ImportOptions(access.AsUser("alice"), "main/undone"); err != nil {
		t.Errorf("an empty folder: %v", err)
	}
	accesstest.WritePageSaying(t, cn.Access, "main/undone/sub/note", "x")
	accesstest.Mirror(t, cn.Access, "main/undone/sub/note")
	if _, err := cn.ImportOptions(access.AsUser("alice"), "main/undone"); err == nil {
		t.Error("a folder with a page in it: no refusal")
	}
	for folder, kind := range map[string]refusal.Refusal{
		layouttest.Own("bob", "x"): refusal.RefusedNotFound, "main/_hidden/x": refusal.RefusedInvalid, "main/a//b": refusal.RefusedInvalid, "../x": refusal.RefusedInvalid,
		layouttest.Own("alice"): refusal.RefusedInvalid, layouttest.Uploads(layouttest.Own("alice")): refusal.RefusedInvalid,
	} {
		if _, err := cn.ImportOptions(access.AsUser("alice"), folder); err == nil {
			t.Errorf("%s: no refusal", folder)
		} else if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != kind {
			t.Errorf("%s: %v, want %v", folder, err, kind)
		}
	}
	if _, err := cn.ImportOptions(access.AsUser("vera"), "main/x"); err == nil {
		t.Error("a viewer's import: no refusal")
	}

	o, err := cn.ImportOptions(access.AsUser("alice"), layouttest.Own("alice", "vault"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Folder != layouttest.Own("alice", "vault") || o.PagePart("a:b") || !o.PagePart("notes") {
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
	shared, err := cn.ImportOptions(access.AsUser("bob"), "main/vault")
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
		if got := WithLineAdded(text, "- L"); got != want {
			t.Errorf("WithLineAdded(%q) = %q, want %q", text, got, want)
		}
	}
	if got := ImportLine("a/my-vault", "a/my-vault/index", "My [Vault] | x\n"); got != "- [[a/my-vault/index|My Vault  x]]" {
		t.Errorf("importLine: %q", got)
	}
	if got := ImportLine("a/my-vault", "a/my-vault/index", ""); got != "- [[a/my-vault/index|my-vault]]" {
		t.Errorf("importLine without a name: %q", got)
	}
}

// TestImportLinksAreWrittenFromTheSpaceImportedInto: an import's pages
// link each other, and the home page links its index, inside the space, by its
// space where the home page is another's; a folder or page no space's
// writes none.
func TestImportLinksAreWrittenFromTheSpaceImportedInto(t *testing.T) {
	isRefusal := func(err error) bool { _, ok := refusal.RefusalOf(err); return ok }
	for _, c := range []struct {
		folder, home, index string
		page, line          string
	}{
		{"dev/v", "dev/index", "dev/v/index", "v/a", "v/index"},
		{"dev/v", "main/index", "dev/v/index", "v/a", "/dev/v/index"},
	} {
		into, err := importFrom(c.folder)
		if got := place.LinkFor(into, "", c.folder+"/a"); err != nil || got != c.page {
			t.Errorf("%s: a page's link %q, %v; want %q", c.folder, got, err, c.page)
		}
		if got, err := importLink(c.home, c.index); err != nil || got != c.line {
			t.Errorf("%s: the home's link %q, %v; want %q", c.home, got, err, c.line)
		}
	}
	if _, err := importFrom("v"); !isRefusal(err) {
		t.Errorf("a folder in no space: %v, want a refusal", err)
	}
	if _, err := importLink("index", "dev/v/index"); !isRefusal(err) {
		t.Errorf("a home page in no space: %v, want a refusal", err)
	}
}

// An import in a store per space asks the home's link (importLink) before
// it makes the home (importHome, its own commit): an index whose name no
// link inside the space can write ("%2e" climbs in a browser) is refused
// with nothing made, the space's home not created either (fix 2's order;
// 6b3b review). The converter's Link (ImportOptions) answers false for
// such a name and for one in no space, true for one inside the space.
func TestImportAsksTheLinkBeforeTheHome(t *testing.T) {
	t.Parallel()
	ss := linksReadersWiki(t)
	ph := sharedtest.HoldPages(t, ss)
	alice := access.AsUser("alice")
	to, err := ss.checkImportFolder(alice, "dev/v")
	if err != nil {
		t.Fatal(err)
	}
	homeThere := func() bool {
		_, _, err := ss.PageStore().Read(context.Background(), to.home)
		return !errors.Is(err, storage.ErrNotExist)
	}
	if homeThere() {
		t.Fatalf("%s there before the import", to.home)
	}
	p := moveVaultPlan("dev/v")
	p.Files = nil
	p.Index.Slug = "dev/v/a%2eb/index"
	_, err = ss.ImportOp(ph, alice, "dev/v", p, moveVaultFiles, "", "")
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedInvalid {
		t.Errorf("an index no link can name: %v, want a refusal", err)
	}
	if homeThere() {
		t.Errorf("%s made by a refused import", to.home)
	}
	opts, err := ss.ImportOptions(alice, "dev/v")
	if err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{"dev/v/a": "v/a", "dev/v/a%2eb": "", "x": "", "ops/x": "/ops/x"} {
		if got, ok := opts.Link(slug); got != want || ok != (want != "") {
			t.Errorf("a store per space: Link(%q) = %q, %v; want %q", slug, got, ok, want)
		}
	}
	// The home made and its commit failed: nothing imported, so made in part,
	// never said as the import saved.
	storetest.GitOn(t, ss.Store)
	ss.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepCommit {
			return errors.New("no commit")
		}
		return nil
	}
	p.Index.Slug = "dev/v/index"
	_, err = ss.ImportOp(ph, alice, "dev/v", p, moveVaultFiles, "", "")
	if _, _, gone := ss.PageStore().Read(context.Background(), p.Index.Slug); !homeThere() || gone == nil || !pagefiles.LandingLeftBy(err).MadeInPart {
		t.Errorf("the home not committed (there %t), the import: %v, %v; want it made in part", homeThere(), gone, err)
	}
}
