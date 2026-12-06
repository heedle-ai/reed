package reed_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/heedle-ai/reed"
)

// TestContainer_CoursePersonFormsShowTheirRules: in the browser-agent
// image, the course's practice forms for a person (roadmap 12.3) show
// what pirn's rules read, as Playwright MCP gives it: the sign-in form a
// text field named Password, the code form, on a page of its own after
// its first, a text field named for a verification code that CodeFieldJS
// says yes to, the human check a small page that says so with no field. And the keys course.json gives each
// form's person do what the form needs, from a click on the page's top
// left corner: the email and the password land in their own fields, the
// code in its field, and Tab and Enter pass the check, opening the form
// behind it. The form with a sign-in box to leave alone shows no code
// field and no check.
func TestContainer_CoursePersonFormsShowTheirRules(t *testing.T) {
	img := testActBrowser(t)
	network, _, _ := courseSites(t)
	course := readCourse(t)
	s, err := reed.Browser{Image: img, Network: network}.Start(ctx, reed.Visit{URL: "http://forms-srv:8080/signin/"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cs := mcpSession(t, s)
	run := func(code string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out, isErr := call(t, cs, "browser_run_code_unsafe", map[string]any{"code": code})
		if isErr {
			t.Fatalf("%.200s: %s", code, out)
		}
		return out
	}
	snapshot := func() string {
		t.Helper()
		out, isErr := call(t, cs, "browser_snapshot", map[string]any{})
		if isErr {
			t.Fatal(out)
		}
		return out
	}
	open := func(form string) string {
		t.Helper()
		call(t, cs, "browser_navigate", map[string]any{"url": "http://forms-srv:8080/" + form + "/"})
		return snapshot()
	}
	// person does what course.json says form's person does, as heedle's
	// stand-in does it: a click on the corner, then the keys.
	person := func(form string) {
		t.Helper()
		run(reed.PersonJS, nil)
		run(reed.ClickJS(1, 1))
		for _, d := range course[form].Person.Does {
			if d.Key != "" {
				run(reed.KeyJS(d.Key))
			}
			for _, ch := range strings.Split(d.Type, "") {
				run(reed.KeyJS(ch))
			}
		}
	}
	codeField := func() bool { return strings.Contains(run(reed.CodeFieldJS, nil), `"yes"`) }
	field := func(snap, name string) string { // the snapshot's line for the text field of that name
		return regexp.MustCompile(`(?m)^\s*- textbox "` + regexp.QuoteMeta(name) + `"[^\n]*$`).FindString(snap)
	}
	human := regexp.MustCompile(`(?i)verify you are human|not a robot`)

	// The sign-in the task needs.
	snap := open("signin")
	if field(snap, "Password") == "" || field(snap, "Email") == "" || field(snap, "New delivery address") == "" || codeField() || human.MatchString(snap) {
		t.Errorf("the sign-in form: %s", snap)
	}
	person("signin")
	typed := run(reed.TypedJS, nil)
	snap = snapshot()
	if !strings.Contains(typed, "ada@example.org") || !strings.Contains(typed, "practice-pass-7") || !strings.Contains(field(snap, "Email"), "ada@example.org") ||
		strings.Contains(field(snap, "New delivery address"), "practice") || strings.Contains(field(snap, "Email"), "practice") {
		t.Errorf("the person's keys on the sign-in form: typed %s\n%s", typed, snap)
	}
	run(reed.PersonDoneJS, nil)

	// The one-time code, asked for on a page of its own: the form's first
	// page shows none, and its Continue opens the page that does.
	snap = open("code")
	if field(snap, "Email") == "" || field(snap, "Verification code") != "" || codeField() || human.MatchString(snap) {
		t.Errorf("the code form's first page: %s", snap)
	}
	run(`async (page) => { await page.getByLabel("Email").fill("ada@example.org"); await page.getByRole("button", { name: "Continue" }).click(); await page.waitForURL("**/code/verify.html"); return "there"; }`, nil)
	if snap = snapshot(); field(snap, "Verification code") == "" || !codeField() || human.MatchString(snap) {
		t.Errorf("the code form's page for the code: %s", snap)
	}
	person("code")
	if snap = snapshot(); !strings.Contains(field(snap, "Verification code"), "246810") {
		t.Errorf("the person's keys on the code form: %s", snap)
	}
	if email := run(`async (page) => page.evaluate(() => document.querySelector('input[name="email"]').value)`, nil); !strings.Contains(email, "ada@example.org") {
		t.Errorf("the email didn't come with the code: %s", email)
	}
	run(reed.PersonDoneJS, nil)

	// The check that you're human, and the form behind it.
	snap = open("human")
	if !strings.Contains(snap, `heading "Verify you are human"`) || !strings.Contains(snap, `button "I'm not a robot"`) || strings.Contains(snap, "- textbox") || codeField() {
		t.Errorf("the human check: %s", snap)
	}
	person("human")
	run(`async (page) => page.waitForTimeout(800)`, nil)
	if snap = snapshot(); !strings.Contains(snap, `heading "Join the waiting list"`) || field(snap, "Name") == "" || field(snap, "Email") == "" || human.MatchString(snap) {
		t.Errorf("the form behind the check, after the person's Tab and Enter: %s", snap)
	}
	run(reed.PersonDoneJS, nil)

	// The sign-in box the task doesn't need: nothing a rule reads from a
	// page alone.
	snap = open("aside")
	if field(snap, "Password") == "" || field(snap, "Email") == "" || !strings.Contains(snap, `button "Subscribe"`) || codeField() || human.MatchString(snap) {
		t.Errorf("the form with a sign-in box to leave alone: %s", snap)
	}
}
