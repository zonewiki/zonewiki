//go:build unix

package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/web"
)

const startNoteSyncSays = "the closed line was synced"

// The server's start turns the background's sync of a save's closed line
// on (Store.KeepNotesSynced): this test binary again, run as zonewiki, and
// a page saved in it.
func TestStartKeepsNotesSynced(t *testing.T) {
	if sock := os.Getenv("ZONE_NOTESYNC_TEST"); sock != "" {
		startNoteSyncServer(sock)
	}
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir, err := os.MkdirTemp("", "ns") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	cmd := exec.Command(os.Args[0], "-test.run=^TestStartKeepsNotesSynced$")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "ZONE_DATA=" + t.TempDir(), "ZONE_NOTESYNC_TEST=" + filepath.Join(dir, "s")}
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), startNoteSyncSays) {
		t.Errorf("%v: %s", err, out)
	}
}

// startNoteSyncServer: zonewiki on the socket sock, till the saved note is
// synced with its last line closed after a save (0), or a minute (1). A
// save syncs the note itself only while its line is open.
func startNoteSyncServer(sock string) {
	closed := make(chan bool, 1000)
	atomicfile.SyncFile = func(f *os.File) error { // before the server starts
		if filepath.Base(f.Name()) == "zonewiki-saved" {
			b, _ := os.ReadFile(f.Name())
			lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
			if bytes.Contains(lines[len(lines)-1], []byte(`"made"`)) {
				closed <- true
			}
		}
		return nil
	}
	go func() {
		if err := startNoteSyncSave(sock); err != nil {
			fmt.Println("no save:", err)
			os.Exit(1)
		}
		select {
		case <-closed:
			fmt.Println(startNoteSyncSays)
			os.Exit(0)
		case <-time.After(time.Minute): // from the save on, however long the start took
			fmt.Println("no closed line was synced")
			os.Exit(1)
		}
	}()
	os.Args = []string{"zonewiki", "--addr", web.SocketPrefix + sock}
	flag.CommandLine = flag.NewFlagSet("zonewiki", flag.ExitOnError)
	main()
	os.Exit(0)
}

// startNoteSyncSave: the wiki named at the server on sock, once it
// answers, and its first page saved.
func startNoteSyncSave(sock string) error {
	client := healthClient([]string{web.SocketPrefix + sock})
	client.Timeout = time.Minute
	client.Jar, _ = cookiejar.New(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		resp, err := client.Get("http://localhost/api/health")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(end) {
			return err
		}
	}
	for _, post := range []struct {
		path string
		form url.Values
	}{
		{"/setup", url.Values{"username": {"alice"}, "password": {"correct horse"}, "again": {"correct horse"}, "for": {"others"}}},
		{"/api/save/main/index", url.Values{"done": {"1"}, "content": {"# Home\n\nChanged.\n"}}},
	} {
		resp, err := client.PostForm("http://localhost"+post.path, post.form)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("%s: %s", post.path, resp.Status)
		}
	}
	return nil
}
