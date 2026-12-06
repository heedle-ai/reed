package reed_test

import (
	"testing"

	"github.com/heedle-ai/reed"
)

// TestInv_CodeFieldReadsTheResultAlone: CodeField reads Playwright MCP's
// answer to CodeFieldJS by its "### Result" section alone. The answer
// repeats the code that ran, which spells both "yes" and "no", so a "no"
// is never read as a yes because the word is in the code (roadmap 12.3;
// found by CI's first run of the container tests: the rule that stops a
// step for a one-time code met every page).
func TestInv_CodeFieldReadsTheResultAlone(t *testing.T) {
	ran := "### Ran Playwright code\n```js\nawait (" + reed.CodeFieldJS + ")(page);\n```\n"
	for answer, want := range map[string]bool{
		"### Result\n\"yes\"\n" + ran: true,
		"### Result\n\"no\"\n" + ran:  false,
		"### Result\n\"yes\"\n":       true,
		ran:                           false,
		"### Error\nno page\n" + ran:  false,
		"":                            false,
	} {
		if got := reed.CodeField(answer); got != want {
			t.Errorf("CodeField(%.40q) = %v, want %v", answer, got, want)
		}
	}
}
