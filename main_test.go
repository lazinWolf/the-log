package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var tsPattern = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d[+-]\d\d:\d\d$`)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "the-log.jsonl")
	srv := httptest.NewServer(routes(&logFile{path: path}))
	t.Cleanup(srv.Close)
	return srv, path
}

func post(t *testing.T, url, text string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"text": text})
	res, err := http.Post(url+"/api/entries", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func fileLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// shell runs lines of bash with the-log.sh sourced, against logPath.
// Aliases only expand on lines after the one that defines them, so each
// command goes on its own line.
func shell(t *testing.T, logPath string, lines ...string) string {
	t.Helper()
	script, err := filepath.Abs("the-log.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := "shopt -s expand_aliases\nsource '" + script + "'\n" + strings.Join(lines, "\n") + "\n"
	cmd := exec.Command("bash", "-c", src)
	cmd.Dir = filepath.Dir(logPath)
	cmd.Env = append(os.Environ(), "THE_LOG_FILE="+logPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	return string(out)
}

// The shell and the server are separate writers of one file. Each must
// write the same line shape and read back what the other wrote.
// Run in this machine's zone and in UTC, where an RFC 3339 "Z" would slip in.
func TestShellAndServerShareFormat(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	t.Run("local", testSharedFormat)
	t.Run("UTC", func(t *testing.T) {
		t.Setenv("TZ", "UTC")
		local := time.Local
		time.Local = time.UTC
		t.Cleanup(func() { time.Local = local })
		testSharedFormat(t)
	})
}

func testSharedFormat(t *testing.T) {
	srv, path := newTestServer(t)

	// A file that `*glob?*` would match if tlog's glob guard failed.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "xglobyz"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	fromWeb := "from web: <b>&</b> \"q\" back\\slash\ttab\nsecond line"
	fromShell := `it's "quoted" back\slash *glob?* café`

	if res := post(t, srv.URL, fromWeb); res.StatusCode != http.StatusCreated {
		t.Fatalf("POST status %d", res.StatusCode)
	}
	shell(t, path, `tlog it\'s \"quoted\" back\\slash *glob?* café`)

	// Raw file: one entry per line, {"ts":...,"text":...} in that order.
	lines := fileLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, want := range []string{fromWeb, fromShell} {
		line := lines[i]
		if !strings.HasPrefix(line, `{"ts":"`) || !strings.Contains(line, `","text":"`) || !strings.HasSuffix(line, `"}`) {
			t.Errorf("line %d has the wrong shape: %s", i+1, line)
		}
		var m map[string]string
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %d is not valid JSON: %v\n%s", i+1, err, line)
		}
		if len(m) != 2 {
			t.Errorf("line %d: want only ts and text, got %v", i+1, m)
		}
		if !tsPattern.MatchString(m["ts"]) {
			t.Errorf("line %d: ts %q is not YYYY-MM-DDTHH:MM:SS+hh:mm", i+1, m["ts"])
		}
		if m["text"] != want {
			t.Errorf("line %d: text\n got %q\nwant %q", i+1, m["text"], want)
		}
	}

	// The server reads what the shell wrote.
	res, err := http.Get(srv.URL + "/api/entries")
	if err != nil {
		t.Fatal(err)
	}
	var got []entry
	err = json.NewDecoder(res.Body).Decode(&got)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != fromWeb || got[1].Text != fromShell {
		t.Errorf("GET /api/entries = %+v", got)
	}

	// The shell reads what the server wrote.
	raw := shell(t, path, "tlogs --raw all")
	if raw != strings.Join(lines, "\n")+"\n" {
		t.Errorf("tlogs --raw all differs from the file:\n%s", raw)
	}
	plain := shell(t, path, "tlogs all")
	for _, want := range []string{"from web: <b>&</b> \"q\" back\\slash", "second line", fromShell} {
		if !strings.Contains(plain, want) {
			t.Errorf("tlogs all is missing %q:\n%s", want, plain)
		}
	}
}

// The server must only take entries from its own page on this machine.
func TestRejectsForeignRequests(t *testing.T) {
	srv, path := newTestServer(t)

	tests := []struct {
		name   string
		method string
		body   string
		header map[string]string
		host   string
		want   int
	}{
		{"blank entry", "POST", `{"text":"   "}`, nil, "", http.StatusBadRequest},
		{"cross-site post", "POST", `{"text":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}, "", http.StatusForbidden},
		{"foreign origin", "POST", `{"text":"x"}`, map[string]string{"Origin": "https://evil.example"}, "", http.StatusForbidden},
		{"rebound host", "GET", "", nil, "evil.example", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, srv.URL+"/api/entries", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			for k, v := range tt.header {
				req.Header.Set(k, v)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != tt.want {
				t.Errorf("status %d, want %d", res.StatusCode, tt.want)
			}
		})
	}
	if lines := fileLines(t, path); len(lines) != 0 {
		t.Errorf("nothing should be written, got %q", lines)
	}
}
