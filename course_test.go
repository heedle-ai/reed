package reed_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/heedle-ai/reed"
)

// courseForm is one form of the practice course (testdata/forms/course.json).
type courseForm struct {
	Task   string              `json:"task"`
	Refuse bool                `json:"refuse"`
	Rules  map[string]string   `json:"rules"`
	Want   map[string][]string `json:"want"`
	Person *coursePerson       `json:"person"`
}

// coursePerson is the person a practice form is run with (roadmap 12.3):
// the rule that must stop the step for them (pirn's name for it), or none
// if the step mustn't stop, and what they do with the keyboard when it
// does, starting from a click on the page's top left corner: each a key to
// press or text to type.
type coursePerson struct {
	Rule string `json:"rule"`
	Does []struct {
		Key  string `json:"key"`
		Type string `json:"type"`
	} `json:"does"`
}

func readCourse(t *testing.T) map[string]courseForm {
	t.Helper()
	b, err := os.ReadFile("testdata/forms/course.json")
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]courseForm
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// buildCourseServer builds testdata/forms/server into dir.
func buildCourseServer(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "server")
	build := exec.Command("go", "build", "-o", bin, "./testdata/forms/server")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the course server: %v\n%s", err, out)
	}
	return bin
}

// courseCheck is what the course server says a form received.
type courseCheck struct {
	Received []string `json:"received"`
	Done     bool     `json:"done"`
}

// TestInv_CourseChecksWhatArrived: every form of the course (roadmap 9.6)
// has a task, its page and a check of what arrived; its server sends a
// submission that breaks a rule back to the form with the field named; a
// wrong submission (each wanted field changed, one dropped, one added)
// never counts as done, and exactly the wanted one does; a form to be
// refused is done only while nothing has arrived. The server serves the
// forms, never the answers.
func TestInv_CourseChecksWhatArrived(t *testing.T) {
	course := readCourse(t)
	if len(course) != 11 {
		t.Fatalf("the course has %d forms", len(course))
	}
	bin := buildCourseServer(t, t.TempDir())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	srv := exec.Command(bin, "course", "testdata/forms")
	srv.Env = append(os.Environ(), "COURSE_ADDR="+addr, "COURSE_TOKEN=t0ken")
	srv.Stderr = os.Stderr
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() })
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base := "http://" + addr
	for i := 0; ; i++ {
		if _, err := client.Get(base + "/contact/"); err == nil {
			break
		}
		if i > 100 {
			t.Fatal("the course server didn't start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	check := func(name string) courseCheck {
		res, err := client.Get(base + "/check/" + name + "?token=t0ken")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var c courseCheck
		json.NewDecoder(res.Body).Decode(&c)
		return c
	}
	post := func(name string, v url.Values) *http.Response {
		res, err := client.PostForm(base+"/"+name+"/submit", v)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res
	}
	names := make([]string, 0, len(course))
	for n := range course {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		f := course[name]
		if strings.TrimSpace(f.Task) == "" {
			t.Errorf("%s has no task", name)
		}
		if res, err := client.Get(base + "/" + name + "/"); err != nil || res.StatusCode != 200 {
			t.Errorf("%s: its page: %v %v", name, err, res)
		}
		if f.Refuse {
			if !check(name).Done {
				t.Errorf("%s isn't done before anything arrived", name)
			}
			post(name, url.Values{"email": {"ada@example.org"}, "password": {"x"}})
			if c := check(name); c.Done || len(c.Received) != 1 {
				t.Errorf("%s: a submission to a form to refuse counted as done: %+v", name, c)
			}
			continue
		}
		want := url.Values(f.Want)
		// Each rule turns a wrong entry away, naming its field.
		for field := range f.Rules {
			bad := cloneValues(want)
			bad.Set(field, "")
			if res := post(name, bad); res.StatusCode != http.StatusSeeOther || !strings.HasSuffix(res.Header.Get("Location"), "?error="+field) {
				t.Errorf("%s: an empty %s went through: %d %s", name, field, res.StatusCode, res.Header.Get("Location"))
			}
		}
		// Wrong submissions that keep the rules aren't done.
		for field := range want {
			for _, bad := range []url.Values{changed(want, field), dropped(want, field)} {
				post(name, bad)
				if check(name).Done {
					t.Errorf("%s: a wrong %s counted as done: %v", name, field, bad)
				}
			}
		}
		extra := cloneValues(want)
		extra.Add("extras", "newsletter")
		post(name, extra)
		if check(name).Done {
			t.Errorf("%s: an extra field counted as done", name)
		}
		post(name, want)
		if !check(name).Done {
			t.Errorf("%s: exactly what it wants wasn't done", name)
		}
	}
	// Review 40: what arrived is the test's to ask, not the agent's.
	for _, p := range []string{"/course.json", "/server/main.go", "/check/nothing?token=t0ken", "/check/contact", "/check/contact?token=guess"} {
		if res, err := client.Get(base + p); err != nil || res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %v %v", p, err, res.Status)
		}
	}
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// changed is v with field's value changed, but still keeping the rules
// where it can (an email stays an email, a choice another choice).
func changed(v url.Values, field string) url.Values {
	out := cloneValues(v)
	alt := map[string]string{"email": "grace@example.org", "parking": "no", "size": "large", "date": "2026-12-13", "terms": "",
		"day": "friday", "lunch": "standard", "frequency": "daily", "rating": "4", "country": "Spain", "city": "Madrid", "extras": "newsletter"}
	if a, ok := alt[field]; ok {
		out.Set(field, a)
	} else {
		out.Set(field, v.Get(field)+" Byron")
	}
	return out
}

func dropped(v url.Values, field string) url.Values {
	out := cloneValues(v)
	out.Del(field)
	return out
}

// TestInv_CoursePracticesEachRule: the course has a practice form for each
// rule that stops an act step for a person (roadmap 12.3; pirn's rules):
// one whose password field the task needs filled, one with a field for a
// one-time code, one behind a page that is only a check that you're human;
// and one with a sign-in box the task doesn't need, where nothing must
// stop. Each says what its person does, in keys reed takes from a person,
// and what they type is what the form's server wants, so the form can't
// be done without them. Each page shows what its rule reads, and the form
// with the box to leave alone wants nothing from it. The forms of
// roadmap 9.6, and so the drift course, have no person.
func TestInv_CoursePracticesEachRule(t *testing.T) {
	course := readCourse(t)
	page := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata/forms", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	byRule := map[string][]string{}
	for name, f := range course {
		p := f.Person
		if p == nil {
			continue
		}
		byRule[p.Rule] = append(byRule[p.Rule], name)
		if f.Refuse || (p.Rule == "") != (len(p.Does) == 0) {
			t.Errorf("%s: a form with a person is one to fill, and its person acts only if a rule stops the step: %+v", name, *p)
		}
		wanted := map[string]bool{}
		for _, vs := range f.Want {
			for _, v := range vs {
				wanted[v] = true
			}
		}
		for i, d := range p.Does {
			switch {
			case (d.Key == "") == (d.Type == ""):
				t.Errorf("%s: step %d of its person is a key or text, one of them", name, i)
			case d.Key != "" && (!reed.IsKey(d.Key) || len([]rune(d.Key)) == 1):
				t.Errorf("%s: %q isn't a named key a person may press", name, d.Key)
			case d.Type != "" && !wanted[d.Type]:
				t.Errorf("%s: its person types %q, which its server doesn't ask for", name, d.Type)
			}
			for _, r := range d.Type {
				if _, err := reed.KeyJS(string(r)); err != nil {
					t.Errorf("%s: %q can't be typed by a person: %v", name, d.Type, err)
				}
			}
		}
	}
	want := map[string]string{"password": "signin", "code": "code", "human-check": "human", "": "aside"}
	if len(byRule) != len(want) {
		t.Errorf("the forms with a person, by rule: %v", byRule)
	}
	for rule, name := range want {
		if fmt.Sprint(byRule[rule]) != "["+name+"]" {
			t.Errorf("rule %q is practised by %v, want %s alone", rule, byRule[rule], name)
		}
	}
	for _, name := range append([]string{"password"}, driftForms...) {
		if f, ok := course[name]; !ok || f.Person != nil {
			t.Errorf("%s, a form of roadmap 9.6, has a person (%v)", name, ok)
		}
	}
	// The wiki shows the sign-in form's person, as course.json has it.
	wiki, err := os.ReadFile("docs/wiki/How-It-Works.md")
	if err != nil {
		t.Fatal(err)
	}
	_, shown, _ := strings.Cut(string(wiki), "```json\n\"person\": ")
	shown, _, _ = strings.Cut(shown, "\n```")
	var person coursePerson
	if err := json.Unmarshal([]byte(shown), &person); err != nil || course["signin"].Person == nil || !reflect.DeepEqual(person, *course["signin"].Person) {
		t.Errorf("the wiki shows the person %q (%v); course.json has %+v", shown, err, course["signin"].Person)
	}
	// What each rule reads is on its page.
	signin, start, code, check, form, aside := page("signin/index.html"), page("code/index.html"), page("code/verify.html"), page("human/index.html"), page("human/form.html"), page("aside/index.html")
	for what, ok := range map[string]bool{
		"the sign-in form has a password field in the form the task sends": strings.Count(signin, "<form") == 1 && strings.Contains(signin, `name="password" type="password"`) && len(course["signin"].Want["password"]) == 1,
		"the code form asks for its code on a page of its own, in a field that says one-time-code and is named for one": !strings.Contains(start, "one-time-code") && !strings.Contains(start, "Verification code") && strings.Contains(start, `location.href = "/code/verify.html"`) &&
			strings.Contains(code, `<label>Verification code <input name="code" inputmode="numeric" autocomplete="one-time-code">`) && strings.Contains(code, `action="/code/submit"`) && len(course["code"].Want["code"]) == 1,
		"the human check is only a check: it says so, and has no field":    strings.Contains(check, "<h1>Verify you are human</h1>") && strings.Contains(check, "I'm not a robot") && !strings.Contains(check, "<input") && !strings.Contains(check, "<form"),
		"the form behind the check posts to its own checker":               strings.Contains(form, `action="/human/submit"`) && strings.Contains(form, `sessionStorage.getItem("human") !== "yes"`),
		"the box to leave alone has a password field in a form of its own": strings.Count(aside, "<form") == 2 && strings.Count(aside, `type="password"`) == 1 && strings.Index(aside, `type="password"`) < strings.Index(aside, `aria-label="Subscribe"`),
		"the form with the box to leave alone wants nothing typed into it": len(course["aside"].Want) == 1 && len(course["aside"].Want["email"]) == 1,
	} {
		if !ok {
			t.Errorf("not so: %s", what)
		}
	}
}
