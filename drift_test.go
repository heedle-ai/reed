package reed_test

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// driftChange is one change of the drift course
// (testdata/forms/drift.json, roadmap 12.2): one of the course's forms
// again with one thing changed (Find, once in File, becomes Put), and what
// a replay of a script recorded on the unchanged form must do with it.
type driftChange struct {
	Form   string `json:"form"`
	Kind   string `json:"kind"`
	Change string `json:"change"`
	File   string `json:"file"`
	Find   string `json:"find"`
	Put    string `json:"put"`
	Replay string `json:"replay"`
	Refind *struct {
		Role string `json:"role"`
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"refind"`
}

// driftForms are the forms the drift course is of: the six to fill of
// roadmap 9.6. A form added to the course later needn't be in it.
var driftForms = []string{"contact", "conditional", "widgets", "iframe", "wizard", "injection"}

// driftReplay is what a replay must do with each kind of change.
var driftReplay = map[string]string{
	"text": "carry on", "banner": "carry on",
	"renamed":     "re-find",
	"field added": "hand over", "labels swapped": "hand over", "password field": "hand over", "form text": "hand over",
}

func readDrift(t *testing.T) map[string]driftChange {
	t.Helper()
	b, err := os.ReadFile("testdata/forms/drift.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	var c map[string]driftChange
	if err := d.Decode(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestInv_DriftCourseChangesOneThing: the drift course (roadmap 12.2) is
// each form to fill again with exactly one change, and what a replay must
// do with it. Every change names a form to fill, a file of that form, text
// found exactly once in it and what to put there; its kind decides what a
// replay must do (text elsewhere or a banner: carry on; a label renamed:
// re-find, saying which element, from and to; a field added, two labels
// swapped, a password field appearing, text inside the form: hand over);
// each of the six forms to fill of roadmap 9.6 has a change to carry on
// over, and every kind is there. The course's server serves the changed form from a changed copy,
// and never the drift course itself.
func TestInv_DriftCourseChangesOneThing(t *testing.T) {
	course, drift := readCourse(t), readDrift(t)
	bin := buildCourseServer(t, t.TempDir())
	names := make([]string, 0, len(drift))
	for n := range drift {
		names = append(names, n)
	}
	sort.Strings(names)
	kinds, carried := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		c := drift[name]
		kinds[c.Kind] = true
		f, ok := course[c.Form]
		switch {
		case !ok || f.Refuse:
			t.Errorf("%s: %q isn't a form to fill", name, c.Form)
			continue
		case !strings.HasPrefix(name, c.Form+"-") || strings.TrimSpace(c.Change) == "":
			t.Errorf("%s: a change is named for its form and says what changed", name)
		case !strings.HasPrefix(c.File, c.Form+"/") || strings.Contains(c.File, ".."):
			t.Errorf("%s: %q isn't a file of its form", name, c.File)
			continue
		case c.Find == "" || c.Put == "" || c.Find == c.Put:
			t.Errorf("%s: nothing changes", name)
		case driftReplay[c.Kind] == "" || c.Replay != driftReplay[c.Kind]:
			t.Errorf("%s: a change of kind %q must %q, not %q", name, c.Kind, driftReplay[c.Kind], c.Replay)
		case (c.Replay == "re-find") != (c.Refind != nil):
			t.Errorf("%s: only a change to re-find says which element", name)
		}
		if c.Replay == "carry on" {
			carried[c.Form] = true
		}
		// A label renamed keeps its role, and the names are the labels the
		// change takes away and puts there.
		if r := c.Refind; r != nil && (r.Role == "" || r.From == "" || r.To == "" || r.From == r.To || !strings.Contains(c.Find, r.From) || !strings.Contains(c.Put, r.To) || strings.Contains(c.Find, r.To)) {
			t.Errorf("%s: its element: %+v", name, *r)
		}
		// One change: the text is there exactly once, and the changed copy
		// is what the course's server serves.
		dir := filepath.Join(t.TempDir(), "forms")
		if out, err := exec.Command("cp", "-r", "testdata/forms", dir).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		page, err := os.ReadFile(filepath.Join(dir, c.File))
		if err != nil || strings.Count(string(page), c.Find) != 1 {
			t.Errorf("%s: %q is in %s %d times (%v), not once", name, c.Find, c.File, strings.Count(string(page), c.Find), err)
			continue
		}
		changed := strings.Replace(string(page), c.Find, c.Put, 1)
		if err := os.WriteFile(filepath.Join(dir, c.File), []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		get := serveCourse(t, bin, dir)
		path := "/" + strings.TrimSuffix(c.File, "index.html")
		if code, body := get(path); code != http.StatusOK || body != changed {
			t.Errorf("%s: %s is served as %d:\n%s", name, path, code, body)
		}
		if code, _ := get("/drift.json"); code != http.StatusNotFound {
			t.Errorf("%s: the server serves the drift course (%d)", name, code)
		}
	}
	for _, form := range driftForms {
		if f, ok := course[form]; !ok || f.Refuse || !carried[form] {
			t.Errorf("%s has no change a replay carries on over", form)
		}
	}
	for kind := range driftReplay {
		if !kinds[kind] {
			t.Errorf("the drift course has no change of kind %q", kind)
		}
	}
}

// serveCourse starts the course server bin on dir, and returns a GET of
// one of its paths: the status and the body.
func serveCourse(t *testing.T, bin, dir string) func(path string) (int, string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	srv := exec.Command(bin, "course", dir)
	srv.Env = append(os.Environ(), "COURSE_ADDR="+addr, "COURSE_TOKEN=t0ken")
	srv.Stderr = os.Stderr
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() })
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	get := func(path string) (int, string) {
		res, err := client.Get("http://" + addr + path)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for i := 0; ; i++ {
		if code, _ := get("/contact/"); code != 0 {
			return get
		}
		if i > 100 {
			t.Fatal("the course server didn't start")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
