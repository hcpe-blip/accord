package markdown

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// FuzzRender feeds Render anything at all. Whatever comes in, it must not panic,
// its output must pass the checker, and it must give the same output twice.
// Headings, Refs and PlainText are held to the same document.
//
//	go test -fuzz=FuzzRender -fuzztime=20s ./internal/markdown/
func FuzzRender(f *testing.F) {
	for _, src := range corpus() {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		checkDocument(t, src)
	})
}

// tokens are what TestRandomDocuments builds documents from: the markers of
// every construct, and the pieces hostile input is made of. Random bytes, which
// is what the fuzzer starts from, rarely line up into nested structure.
var tokens = []string{
	"\n", "\n", "\n", "\n\n", "\n\n", " ", " ", "  ", "    ", "\t", "a", "b", "foo", "bar baz", "x y", "é", "1", "2",
	"- ", "* ", "+ ", "1. ", "2) ", "10. ", "> ", ">", "# ", "## ", "#", "- [ ] ", "- [x] ", "[ ] ", "[x] ",
	"---", "***", "===", "```", "```go", "~~~", "`", "``", "|", " | ", "|-", "-|", ":-:", "--", "-", "=", ":",
	"*", "**", "***", "_", "__", "~", "~~", "[", "]", "(", ")", "![", "[[", "]]", "[[a]]", "[[a|b]]", "|", "\\", "!", "<", ">",
	"&", "&amp;", "&lt;", "&#60;", "&#x3C;", "&#10;", "&#0;", "&colon;", "&Tab;", "\"", "'", ".", ",", ";", "/", "?", "#", "%", "%20",
	"[r]", "[r][]", "[a][r]", "[r]: /u\n", "[r]: javascript:x \"t\"\n", "(/u)", "(/u \"t\")", "(<a b>)", "(javascript:x)", "(data:x)",
	"http://", "https://e.xx/p", "http://e.xx/a_b(c)", "<https://e.xx>", "<x@y.zz>", "<javascript:x>", "javascript:", "mailto:",
	"<script>", "</script>", "<b>", "<img src=x onerror=y>", " onclick=\"x\"", "\" onmouseover=\"x", "\r", "\r\n", "\x00", "\xff", "\u00A0", "\u200B",
}

// TestRandomDocuments holds a few thousand documents of random structure to
// what must hold for any document. The seed is fixed: a failure repeats.
func TestRandomDocuments(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var doc strings.Builder
		for n := rng.IntN(40) + 1; n > 0; n-- {
			doc.WriteString(tokens[rng.IntN(len(tokens))])
		}
		checkDocument(t, doc.String())
	}
}

// pathological returns inputs built to make a Markdown parser slow: n
// repetitions of the patterns that cost a naive one time in the square of n.
func pathological(n int) map[string]string {
	rep := strings.Repeat
	var runs, nested strings.Builder
	for i := 1; i*i < 2*n; i++ {
		runs.WriteString(rep("`", i) + "a ")
	}
	for i := 0; i*i < 2*n; i++ {
		nested.WriteString(rep(" ", 2*i) + "- a\n")
	}
	return map[string]string{
		"stars":                     rep("*", n),
		"spaced stars":              rep("* ", n),
		"stars in words":            rep("a*", n),
		"openers":                   rep("*a ", n),
		"closers":                   rep("a* ", n),
		"openers of two lengths":    rep("*a **b ", n),
		"openers then closers":      rep("*a _b ~c ", n) + rep("c~ b_ a* ", n),
		"strong then closers":       rep("**a ", n) + rep("a** ", n),
		"underscores":               rep("_", n),
		"tildes":                    rep("~", n) + rep("~~a ", n) + rep("a~", n),
		"open brackets":             rep("[", n),
		"close brackets":            rep("]", n),
		"nested brackets":           rep("[", n) + "a" + rep("]", n),
		"bracket pairs":             rep("[a]", n),
		"open references":           rep("[[a", n),
		"references":                rep("[[a]] ", n),
		"open images":               rep("![", n) + rep("]", n),
		"nested images":             rep("![", n) + rep("a](b)", n),
		"nested links":              rep("[", n) + rep("a](b)", n),
		"refused nested links":      rep("[", n) + rep("a](javascript:b)", n),
		"emphasis in a link":        rep("[*a", n) + rep("*](b)", n),
		"open destinations":         rep("[a](", n),
		"open angle destinations":   rep("[a](<b", n),
		"open titles":               rep("[a](b \"", n) + rep("[a](b '", n) + rep("[a](b (", n),
		"open parentheses":          rep("[a]((", n),
		"open labels":               rep("[a][", n),
		"titles over lines":         rep("[a](b \"c\n", n),
		"backticks":                 rep("`", n),
		"backtick runs":             runs.String(),
		"open code spans":           rep("`a ``b ", n),
		"code spans":                rep("`a` ", n),
		"quote markers":             rep(">", n),
		"spaced quote markers":      rep("> ", n),
		"deep quotes on each line":  rep(rep("> ", 60)+"a\n", n/60+1),
		"quotes then lazy lines":    rep("> ", n) + "a\n" + rep("b\n", n),
		"list markers":              rep("- ", n),
		"ordered markers":           rep("1. ", n),
		"quotes and lists":          rep("> - ", n),
		"nested lists":              nested.String(),
		"indentation":               rep(rep(" ", 200)+"- a\n", n/200+1),
		"ampersands":                rep("&", n) + rep("&a", n) + rep("&amp;", n),
		"angle brackets":            rep("<", n) + rep("<a", n) + rep("<a:", n) + rep("<a@", n),
		"URL schemes":               rep("http://", n),
		"URLs":                      rep("http://a.b/c ", n),
		"URL in parentheses":        "http://a.b/" + rep("(", n) + rep(")", 2*n),
		"URL with entities":         "http://a.b/" + rep("&a;", n),
		"URLs with underscores":     rep("http://a_", n),
		"letters":                   rep("h", n) + rep("H", n),
		"backslashes":               rep("\\", n),
		"wide table":                rep("a|", n/20+1) + "\n" + rep("-|", n/20+1) + "\n" + rep("a\n", n),
		"long table":                "a|b\n-|-\n" + rep("c|d\n", n),
		"pipes":                     rep("|", n) + "\n" + rep("-|", n),
		"definitions":               rep("[a]: /b\n", n),
		"defined references":        "[a]: /b\n\n" + rep("[a] ", n),
		"long label":                "[" + rep("a", n) + "]: /b\n\n[" + rep("a", n) + "]",
		"long paragraph, underline": rep("a\n", n) + "===",
		"headings":                  rep("# a\n", n),
		"headings with taken ids":   rep("# a-1\n# a\n", n),
		"fences":                    rep("```\n", n),
		"blank lines":               rep("\n", n) + rep(" ", n) + rep("\t", n),
		"hard breaks":               rep("a  \n", n),
		"tasks":                     rep("- [ ] ", n),
	}
}

// Time must grow with the size of the input, not with its square. A parser
// that is quadratic on one of these needs minutes for it, so the bound is far
// from what an honest run takes, even on a busy machine.
func TestPathologicalInput(t *testing.T) {
	const n = 20000
	const limit = 10 * time.Second
	for name, src := range pathological(n) {
		start := time.Now()
		out := Render(src)
		Headings(src)
		Refs(src)
		PlainText(src)
		if took := time.Since(start); took > limit {
			t.Errorf("%s: %d bytes took %v", name, len(src), took)
		}
		// Nothing a document is made of costs more than a table cell that is
		// padded in, and those are bounded.
		if len(out) > 50*len(src)+20*maxAutoCells {
			t.Errorf("%s: %d bytes in, %d bytes out", name, len(src), len(out))
		}
		if err := checkFragment(out); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
