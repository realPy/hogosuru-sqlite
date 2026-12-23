// Package e2e tests the page of docs in a headless Chrome. Build it first, with
// build.sh.
package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func chrome(t *testing.T) string {
	if c := os.Getenv("CHROME"); c != "" {
		return c
	}
	for _, c := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	t.Skip("no Chrome, set CHROME")
	return ""
}

// run opens a page of testdata, until it posts its result.
func run(t *testing.T, name string) {
	t.Parallel()
	browser := chrome(t)
	done := make(chan string, 1)
	mux := http.NewServeMux()
	mux.Handle("/app/", http.StripPrefix("/app/", http.FileServer(http.Dir("../docs"))))
	mux.Handle("/", http.FileServer(http.Dir("testdata")))
	mux.HandleFunc("POST /done", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		select {
		case done <- string(b):
		default:
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.Command(browser, "--headless=new", "--disable-gpu", "--no-first-run", "--window-size=1280,860", "--user-data-dir="+t.TempDir(), "--enable-logging=stderr", srv.URL+"/"+name)
	if testing.Verbose() {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Signal(os.Interrupt)
		cmd.Wait()
		time.Sleep(200 * time.Millisecond) // Chrome still writes in its directory
	}()
	select {
	case s := <-done:
		t.Log("\n" + s)
		if !strings.HasSuffix(s, "ALL GOOD") {
			t.Fail()
		}
	case <-time.After(60 * time.Second):
		t.Fatal("timeout")
	}
}

// TestWorker talks to the worker of the database, without the page.
func TestWorker(t *testing.T) { run(t, "worker.html") }

// TestPage uses the page as somebody would.
func TestPage(t *testing.T) { run(t, "page.html") }
