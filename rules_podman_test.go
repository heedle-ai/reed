package reed_test

import (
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
		if out := run(reed.CodeFieldJS); !strings.Contains(out, `"`+want+`"`) {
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
