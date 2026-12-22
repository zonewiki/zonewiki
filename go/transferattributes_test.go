package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// transferAttributesHost: in the test binary run again as a process on a
// host whose git config has the filter mark (gitrepo takes the environment
// as the process starts), the file the filter leaves when it runs; "" once
// that run is over, in the test that started it.
func transferAttributesHost(t *testing.T) (ran string) {
	t.Helper()
	if ran = os.Getenv("ZONE_TEST_FILTER_RAN"); ran != "" {
		return ran
	}
	home := t.TempDir()
	config, ran := filepath.Join(home, "config"), filepath.Join(home, "ran")
	if err := os.WriteFile(config, []byte("[filter \"mark\"]\n\tsmudge = \"touch '"+ran+"'; cat\"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+config, "ZONE_TEST_FILTER_RAN="+ran)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("on the host with the filter: %v\n%s", err, out)
	}
	return ""
}

// transferAttributesWiki: transferSpacesWiki's with a big page and a
// committed .gitattributes in each repository that would write it out four
// times as big, change a page's line ends and run the filter mark.
func transferAttributesWiki(t *testing.T, big string) string {
	t.Helper()
	extra := map[string]map[string]string{}
	for folder := range transferSpacesRepos {
		extra[folder] = map[string]string{"big.md": big, "crlf.md": "one\r\ntwo\n"}
	}
	data := transferSpacesWiki(t, extra)
	for folder := range transferSpacesRepos {
		dir := filepath.Join(data, filepath.FromSlash(folder))
		transferSpacesWrite(t, dir, map[string]string{".gitattributes": "*.md filter=mark\nbig.md working-tree-encoding=UTF-32\ncrlf.md text eol=crlf\n"})
		transferSpacesGit(t, dir, "add", ".gitattributes")
		transferSpacesGit(t, dir, "commit", "-q", "-m", "attributes")
	}
	return data
}

// A .gitattributes in an archive's histories does nothing at an import,
// in any repository: each file is written as it is stored, so --max-size,
// which counts that, holds for what is on disk; no filter of the host's
// git config runs, at the export neither; and nothing shows as changed.
func TestAnArchivesAttributesDoNothingAtImport(t *testing.T) {
	big := strings.Repeat("a", 100_000)
	ran := transferAttributesHost(t)
	if ran == "" {
		return
	}
	file := transferSpacesExport(t, transferAttributesWiki(t, big))
	if _, err := os.Stat(ran); err == nil {
		t.Error("the host's filter ran at the export")
		_ = os.Remove(ran)
	}
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to, "--max-size", "400KB"); err != nil {
		t.Fatalf("import: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the host's filter ran at the import")
	}
	for folder := range transferSpacesRepos {
		dir := filepath.Join(to, filepath.FromSlash(folder))
		for name, want := range map[string]string{"big.md": big, "crlf.md": "one\r\ntwo\n"} {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
				t.Errorf("%s: %s has %d bytes (%v), want the %d stored", folder, name, len(b), err, len(want))
			}
		}
		if got := transferSpacesGit(t, dir, "status", "--porcelain", "--untracked-files=no"); got != "" {
			t.Errorf("%s: shown as changed: %q", folder, got)
		}
	}
}
