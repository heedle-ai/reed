package reed_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/heedle-ai/reed"
)

// TestContainer_ActReadsCodeFields: CodeFieldJS says whether the page
// shows a field for a one-time code (roadmap 12.3): no on a form without
// one, and with one that is hidden; yes with one in the page, in an open
// shadow root, and in a frame; and a page that replaces its own
// querySelectorAll and getAttribute, to hide the field from a script of
// the page's, changes nothing, since the field is read in an isolated
// world. Reading it changes nothing in the page.
func TestContainer_ActReadsCodeFields(t *testing.T) {
	img := testActBrowser(t)
	network, _, _ := courseSites(t)
	s, err := reed.Browser{Image: img, Network: network}.Start(ctx, reed.Visit{URL: "http://forms-srv:8080/contact/"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cs := mcpSession(t, s)
	run := func(code string) string {
		t.Helper()
		out, isErr := call(t, cs, "browser_run_code_unsafe", map[string]any{"code": code})
		if isErr {
			t.Fatalf("%.200s: %s", code, out)
		}
		return out
	}
	says := func(want, when string) {
		t.Helper()
		if out := run(reed.CodeFieldJS); reed.CodeField(out) != (want == "yes") || !strings.HasPrefix(out, "### Result\n\""+want+"\"\n") {
			t.Errorf("%s: %s", when, out)
		}
	}
	for _, form := range []string{"contact", "iframe", "password"} {
		call(t, cs, "browser_navigate", map[string]any{"url": "http://forms-srv:8080/" + form + "/"})
		says("no", "the "+form+" form, which asks for no code")
	}
	call(t, cs, "browser_navigate", map[string]any{"url": "http://forms-srv:8080/contact/"})
	before := run(`async (page) => page.content()`)
	says("no", "the contact form")
	if after := run(`async (page) => page.content()`); after != before {
		t.Error("reading the page for a code field changed it")
	}
	// A hidden one isn't a field shown.
	run(`async (page) => page.evaluate(() => { const i = document.createElement("input"); i.type = "hidden"; i.setAttribute("autocomplete", "one-time-code"); i.id = "h"; document.body.append(i); const j = document.createElement("input"); j.setAttribute("autocomplete", "one-time-code"); j.style.display = "none"; j.id = "n"; document.body.append(j); })`)
	says("no", "a hidden code field")
	// The page hides its fields from scripts of its own world.
	run(`async (page) => page.evaluate(() => { Document.prototype.querySelectorAll = () => []; Element.prototype.querySelectorAll = () => []; Element.prototype.getAttribute = () => null; document.getElementById("n").style.display = ""; })`)
	says("yes", "a code field in the page, which the page's own script can't find")
	run(`async (page) => page.evaluate(() => { document.getElementById("n").remove(); const host = document.createElement("div"); document.body.append(host); host.attachShadow({ mode: "open" }).innerHTML = '<input autocomplete="One-Time-Code">'; })`)
	says("yes", "a code field in an open shadow root")
	call(t, cs, "browser_navigate", map[string]any{"url": "http://forms-srv:8080/iframe/"})
	says("no", "the iframe form")
	run(`async (page) => page.frames()[1].evaluate(() => { const i = document.createElement("input"); i.setAttribute("autocomplete", "one-time-code"); document.body.append(i); })`)
	says("yes", "a code field in a frame")
}

// TestContainer_ActPersonScrollsAndPastes: while a person drives (roadmap
// 12.3), the mouse wheel scrolls the page (ScrollJS), and what they paste
// goes into the focused field as typed by them (PasteJS): the field is
// marked, so frames mask it, and TypedJS answers its value. With no field
// focused nothing is pasted. Neither opens the hold: what the page sends
// when pasted into or scrolled is held, counted as held and not as sent by
// them, and the form receives nothing.
func TestContainer_ActPersonScrollsAndPastes(t *testing.T) {
	img := testActBrowser(t)
	network, check, _ := courseSites(t)
	s, err := reed.Browser{Image: img, Network: network}.Start(ctx, reed.Visit{URL: "http://forms-srv:8080/contact/"})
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
	call(t, cs, "browser_navigate", map[string]any{"url": "http://forms-srv:8080/contact/"})
	run(reed.PersonJS, nil)
	// Nothing is focused: nothing to paste into.
	nowhere, _ := reed.PasteJS("nowhere to go")
	if out, isErr := call(t, cs, "browser_run_code_unsafe", map[string]any{"code": nowhere}); !isErr {
		t.Errorf("a paste with no field focused: %s", out)
	}
	var box struct{ X, Y, Width, Height float64 }
	if json.Unmarshal([]byte(result(t, run(`async (page) => JSON.stringify(await page.getByLabel("Message").boundingBox())`, nil))), &box) != nil || box.Width == 0 {
		t.Fatal("no message box")
	}
	run(reed.ClickJS(int(box.X+5), int(box.Y+5)))
	const pasted = "s3cret pasted here\nand a second line"
	if out := run(reed.PasteJS(pasted)); !strings.Contains(out, "s3cret pasted here") {
		t.Errorf("the paste answered %s", out)
	}
	if typed := run(reed.TypedJS, nil); !strings.Contains(typed, "s3cret pasted here") {
		t.Errorf("what was pasted isn't among what was typed: %s", typed)
	}
	if got := result(t, run(`async (page) => page.evaluate(() => { const m = document.querySelector("textarea"); return m.hasAttribute("data-heedle-typed") + ":" + JSON.stringify(m.value); })`, nil)); !strings.Contains(got, "true:") || !strings.Contains(got, `s3cret pasted here\nand a second line`) {
		t.Errorf("the message box after the paste: %s", got)
	}
	// The page sends when it is pasted into, and when it is scrolled:
	// neither is the person sending.
	run(`async (page) => page.evaluate(() => { document.querySelector("textarea").addEventListener("input", () => fetch("/contact/submit", { method: "POST", body: "message=on-input" })); addEventListener("scroll", () => fetch("/contact/submit", { method: "POST", body: "message=on-scroll" })); document.body.style.height = "5000px"; })`, nil)
	run(`async (page) => page.waitForTimeout(3500)`, nil) // past PersonWindow of the click
	run(reed.PasteJS(" more"))
	run(reed.ScrollJS(100, 100, 0, 600))
	run(`async (page) => page.waitForTimeout(800)`, nil)
	if y := result(t, run(`async (page) => String(await page.evaluate(() => scrollY))`, nil)); y == `"0"` || y == "0" {
		t.Errorf("the wheel didn't scroll the page: scrollY %s", y)
	}
	if done := run(reed.PersonDoneJS, nil); strings.Contains(done, "submit") {
		t.Errorf("a paste or a scroll sent as the person: %s", done)
	}
	if held := run(reed.HeldJS, nil); strings.Count(held, "POST http://forms-srv:8080/contact/submit") < 2 {
		t.Errorf("what the page sent when pasted into and scrolled wasn't held: %s", held)
	}
	if c := check("contact"); len(c.Received) != 0 {
		t.Errorf("the form received %v", c.Received)
	}
}
