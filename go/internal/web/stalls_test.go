package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/plaintest"
)

// stallServer: a server behind noStalls with a short stallTime, and what
// its routes found, one result per request.
func stallServer(t *testing.T) (addr string, results chan error) {
	t.Helper()
	plaintest.Alone(t)
	old := stallTime
	stallTime = 300 * time.Millisecond
	results = make(chan error, 10)
	mux := http.NewServeMux()
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err == nil {
			_, err = fmt.Fprintf(w, "%d bytes", len(b))
		}
		results <- err
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 1<<20)
		var err error
		for i := 0; i < 256 && err == nil; i++ {
			_, err = w.Write(chunk)
		}
		results <- err
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		time.Sleep(3 * stallTime)
		if err := r.Context().Err(); err != nil {
			results <- err
			return
		}
		_, err := io.WriteString(w, "done")
		results <- err
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		results <- nil
	})
	srv := httptest.NewServer(noStalls(mux))
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
		stallTime = old
	})
	return srv.Listener.Addr().String(), results
}

func result(t *testing.T, results chan error) error {
	t.Helper()
	select {
	case err := <-results:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the route is still waiting for the client")
		return nil
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

func TestABodyThatStopsComingFails(t *testing.T) {
	addr, results := stallServer(t)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "POST /read HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nabc")
	if err := result(t, results); !isTimeout(err) {
		t.Fatalf("got %v, want a timeout", err)
	}
	// And the connection is closed, not kept for the rest.
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(conn); err != nil {
		t.Fatalf("the connection stays open: %v", err)
	}
}

func TestABodyNeverReadDoesntHoldTheConnection(t *testing.T) {
	addr, results := stallServer(t)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "POST /empty HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nabc")
	if err := result(t, results); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(conn); err != nil {
		t.Fatalf("the connection stays open: %v", err)
	}
}

func TestASlowBodyThatKeepsComingIsRead(t *testing.T) {
	addr, results := stallServer(t)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "POST /read HTTP/1.1\r\nHost: x\r\nContent-Length: 8\r\n\r\n")
	for i := 0; i < 8; i++ { // 800 ms in all, never 300 ms without a byte
		time.Sleep(100 * time.Millisecond)
		fmt.Fprint(conn, "x")
	}
	if err := result(t, results); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(resp.Body); string(b) != "8 bytes" {
		t.Fatalf("got %q", b)
	}
}

func TestAResponseNobodyReadsFails(t *testing.T) {
	addr, results := stallServer(t)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "GET /big HTTP/1.1\r\nHost: x\r\n\r\n")
	if err := result(t, results); !isTimeout(err) {
		t.Fatalf("got %v, want a timeout", err)
	}
}

func TestAResponseReadSlowlyArrivesWhole(t *testing.T) {
	addr, results := stallServer(t)
	resp, err := http.Get("http://" + addr + "/big")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	n, buf := 0, make([]byte, 16<<20)
	for {
		m, err := io.ReadFull(resp.Body, buf)
		n += m
		if err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond) // 16 pauses: longer in all than stallTime
	}
	if err := result(t, results); err != nil || n != 256<<20 {
		t.Fatalf("%d bytes, %v", n, err)
	}
}

func TestASlowRouteIsNotAStall(t *testing.T) {
	// The route takes longer than stallTime, after the body and before
	// the response; and so does the pause between two requests on one
	// connection, whose second answers without a body.
	addr, results := stallServer(t)
	client := &http.Client{}
	for _, body := range []string{"", "some text"} {
		resp, err := client.Post("http://"+addr+"/slow", "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err := result(t, results); err != nil || string(b) != "done" {
			t.Fatalf("%q, %v", b, err)
		}
	}
	time.Sleep(2 * stallTime)
	resp, err := client.Get("http://" + addr + "/empty")
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("%v, %v", resp, err)
	}
	resp.Body.Close()
}

// A form whose first field, the user of its page, doesn't come: refused
// within stallTime in all, also where it keeps coming a byte at a time; one
// that breaks off is refused too. None is taken for a form that names no
// one: bob's session, due for it, isn't renewed.
func TestAFormWhoseFirstFieldDoesntComeIsRefused(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	now := wk.Store.Now()
	wk.Store.Clock = func() time.Time { return now }
	cookie := gateSession(t, wk, "bob")
	now = now.Add(2 * 24 * time.Hour)
	addr := stallForms(t, web(wk).NewHandler())
	pause := stallTime / 6 // read here: a sender may outlive the test, which puts stallTime back
	for what, c := range map[string]struct {
		send   func(net.Conn)
		status int
	}{
		"stands still": {func(net.Conn) {}, http.StatusRequestTimeout},
		"a byte now and then": {func(conn net.Conn) {
			for range 100 { // 5 s in all, never stallTime without a byte
				time.Sleep(pause)
				if _, err := io.WriteString(conn, "a"); err != nil {
					return
				}
			}
		}, http.StatusRequestTimeout},
		"breaks off": {func(conn net.Conn) { _ = conn.(*net.TCPConn).CloseWrite() }, http.StatusBadRequest},
	} {
		for _, kind := range []string{"application/x-www-form-urlencoded", "multipart/form-data; boundary=x"} {
			conn := stallPost(t, addr, kind, cookie, 1000)
			if strings.HasPrefix(kind, "multipart") {
				fmt.Fprint(conn, "--x\r\nContent-Disposition: form-data; name=\"page_user\"\r\n\r\nal")
			} else {
				fmt.Fprint(conn, "page_user=al")
			}
			start := time.Now()
			go c.send(conn)
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatalf("%s, %s: %v", what, kind, err)
			}
			if took := time.Since(start); resp.StatusCode != c.status || len(resp.Cookies()) != 0 || took > 8*stallTime {
				t.Errorf("%s, %s: %s after %v, cookies %v", what, kind, resp.Status, took, resp.Cookies())
			}
		}
	}
}

// Only the first field is limited in all: an upload behind it takes longer
// than that, as long as it moves.
func TestALongUploadGoesOnAfterItsPagesUser(t *testing.T) {
	read := make(chan error, 1)
	addr := stallForms(t, noStalls(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		named, ok, err := pageNamed(r)
		if err != nil || !ok || named != "alice" {
			t.Errorf("named %q %v, %v", named, ok, err)
		}
		b, err := io.ReadAll(r.Body)
		if err == nil && string(b) != "page_user=alice&text="+strings.Repeat("x", 15) {
			err = fmt.Errorf("got %q", b)
		}
		read <- err
	})))
	conn := stallPost(t, addr, "application/x-www-form-urlencoded", nil, 36)
	fmt.Fprint(conn, "page_user=alice&text=")
	for range 15 { // 2.5 times stallTime in all, never that long without a byte
		time.Sleep(stallTime / 6)
		fmt.Fprint(conn, "x")
	}
	if err := result(t, read); err != nil {
		t.Fatal(err)
	}
}

// stallForms: a server of h, which has noStalls, with a short stallTime; its
// address.
func stallForms(t *testing.T, h http.Handler) (addr string) {
	t.Helper()
	plaintest.Alone(t)
	old := stallTime
	stallTime = 300 * time.Millisecond
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
		stallTime = old
	})
	return srv.Listener.Addr().String()
}

// stallPost: a connection with a form's request on it up to its body, of
// length bytes.
func stallPost(t *testing.T, addr, kind string, cookie *http.Cookie, length int) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprintf(conn, "POST /api/save/main/notes HTTP/1.1\r\nHost: localhost\r\nContent-Type: %s\r\nContent-Length: %d\r\n", kind, length)
	if cookie != nil {
		fmt.Fprintf(conn, "Cookie: %s=%s\r\n", cookie.Name, cookie.Value)
	}
	fmt.Fprint(conn, "\r\n")
	return conn
}
