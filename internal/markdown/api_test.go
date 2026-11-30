package markdown

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// sample is one document for all four functions: a page as the interface shows
// them, with references in every place they can be and in the places they are not.
var sample = lines(
	"# Loan *service*",
	"",
	`Intro with [[entity:lending.loan]] and a [link](https://example.com "t").`,
	"",
	"## Endpoints",
	"",
	"- [[endpoint:GET /loans|list loans]]",
	"- [ ] document `POST /loans` [[endpoint:POST /loans]]",
	"",
	"> See [[decision:0007]].",
	"",
	"## Endpoints",
	"",
	"| Field | Type |",
	"|-------|:----:|",
	"| id | [[entity:lending.loan]] |",
	"| a \\| b | `[[not:a-ref]]` |",
	"",
	"```go",
	"// [[not:a-ref]]",
	`fmt.Println("hi")`,
	"",
	"x := 1",
	"```",
	"",
	`![diagram of [[entity:lending.loan|loans]]](/img.png "T")`,
	"",
	"Setext & <b>raw</b>",
	"-------------------",
	"",
	"Line one  ",
	"line two &amp; three.",
	"",
	"***",
)

func TestSampleRenders(t *testing.T) {
	want := lines(
		`<h1 id="loan-service">Loan <em>service</em></h1>`,
		`<p>Intro with <a class="ref" data-ref="entity:lending.loan" href="#/ref/entity:lending.loan">entity:lending.loan</a> and a <a href="https://example.com" title="t" rel="noopener noreferrer">link</a>.</p>`,
		`<h2 id="endpoints">Endpoints</h2>`,
		`<ul>`,
		`<li><a class="ref" data-ref="endpoint:GET /loans" href="#/ref/endpoint:GET%20%2Floans">list loans</a></li>`,
		`<li class="task"><input type="checkbox" disabled> document <code>POST /loans</code> <a class="ref" data-ref="endpoint:POST /loans" href="#/ref/endpoint:POST%20%2Floans">endpoint:POST /loans</a></li>`,
		`</ul>`,
		`<blockquote>`,
		`<p>See <a class="ref" data-ref="decision:0007" href="#/ref/decision:0007">decision:0007</a>.</p>`,
		`</blockquote>`,
		`<h2 id="endpoints-1">Endpoints</h2>`,
		`<table>`,
		`<thead>`,
		`<tr>`,
		`<th>Field</th>`,
		`<th style="text-align:center">Type</th>`,
		`</tr>`,
		`</thead>`,
		`<tbody>`,
		`<tr>`,
		`<td>id</td>`,
		`<td style="text-align:center"><a class="ref" data-ref="entity:lending.loan" href="#/ref/entity:lending.loan">entity:lending.loan</a></td>`,
		`</tr>`,
		`<tr>`,
		`<td>a | b</td>`,
		`<td style="text-align:center"><code>[[not:a-ref]]</code></td>`,
		`</tr>`,
		`</tbody>`,
		`</table>`,
		`<pre><code class="language-go">// [[not:a-ref]]`,
		`fmt.Println(&quot;hi&quot;)`,
		``,
		`x := 1`,
		`</code></pre>`,
		`<p><img src="/img.png" alt="diagram of loans" title="T" loading="lazy"></p>`,
		`<h2 id="setext-b-raw-b">Setext &amp; &lt;b&gt;raw&lt;/b&gt;</h2>`,
		`<p>Line one<br>`,
		`line two &amp; three.</p>`,
		`<hr>`,
	)
	if got := Render(sample); got != want {
		t.Errorf("Render(sample)\n got: %q\nwant: %q", got, want)
	}
}

func TestHeadings(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Heading
	}{
		{"the sample", sample, []Heading{
			{1, "Loan service", "loan-service"},
			{2, "Endpoints", "endpoints"},
			{2, "Endpoints", "endpoints-1"},
			{2, "Setext & <b>raw</b>", "setext-b-raw-b"},
		}},
		{"no headings", "just a paragraph\n", []Heading{}},
		{"nothing", "", []Heading{}},
		{"every level", "# a\n## b\n### c\n#### d\n##### e\n###### f\n", []Heading{
			{1, "a", "a"}, {2, "b", "b"}, {3, "c", "c"}, {4, "d", "d"}, {5, "e", "e"}, {6, "f", "f"},
		}},
		{"markup is stripped from the text", "# A `code` **bold** [link](/x) ![alt](/i.png) [[t|label]] &amp; \\*\n", []Heading{
			{1, "A code bold link alt label & *", "a-code-bold-link-alt-label"},
		}},
		{"headings inside other blocks, in document order", "> ## Quoted\n\n- # Listed\n\n1. text\n\n   Setext\n   ===\n", []Heading{
			{2, "Quoted", "quoted"}, {1, "Listed", "listed"}, {1, "Setext", "setext"},
		}},
		{"a heading in code is no heading", "```\n# no\n```\n\n    # no\n\n`# no`\n", []Heading{}},
		{"same text, same slug, different ids", "# Übersicht\n# übersicht\n# ÜBERSICHT!\n", []Heading{
			{1, "Übersicht", "übersicht"}, {1, "übersicht", "übersicht-1"}, {1, "ÜBERSICHT!", "übersicht-2"},
		}},
		{"a numbered id that is taken is not handed out twice", "# a\n# a\n# a 1\n# a\n", []Heading{
			{1, "a", "a"}, {1, "a", "a-1"}, {1, "a 1", "a-1-1"}, {1, "a", "a-2"},
		}},
		{"no letters, no digits", "# !!!\n#\n", []Heading{{1, "!!!", "section"}, {1, "", "section-1"}}},
		{"a line break in a heading is a space", "one\ntwo\n===\n", []Heading{{1, "one two", "one-two"}}},
	}
	for _, c := range cases {
		got := Headings(c.in)
		if got == nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Headings(%q)\n got: %#v\nwant: %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestRefs(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"the sample", sample, []string{
			"entity:lending.loan", "endpoint:GET /loans", "endpoint:POST /loans", "decision:0007", "entity:lending.loan",
		}},
		{"no references", "a [link](/x) and [brackets]\n", []string{}},
		{"nothing", "", []string{}},
		{"in order, duplicates included", "[[b]] [[a]] [[b]]\n\n[[a|label]]\n", []string{"b", "a", "b", "a"}},
		{"the target, not the label", "[[entity:x|the label]] [[ padded | l ]]\n", []string{"entity:x", "padded"}},
		{"not in code", "`[[a]]` ``[[b]]``\n\n```\n[[c]]\n```\n\n    [[d]]\n\n~~~\n[[e]]\n", []string{}},
		{"in every block", "# [[a]]\n\n- [[b]]\n  1. [ ] [[c]]\n\n> [[d]]\n\n| [[e]] |\n|---|\n| [[f]] |\n\n[[g]]\n===\n", []string{"a", "b", "c", "d", "e", "f", "g"}},
		{"in emphasis and next to a link", "*[[a]]* **[[b]]** ~~[[c]]~~ [x](/y)[[d]]\n", []string{"a", "b", "c", "d"}},
		{"not in alt text, which Render shows as text", "![alt [[a]]](/i.png) [[b]]\n", []string{"b"}},
		{"what is not a reference", "[[]] [[|l]] [[a]b]] [a] \\[[b]]\n", []string{}},
		{"the target as written", "[[a&b<c>\"d\"]] [[ø/å é]]\n", []string{`a&b<c>"d"`, "ø/å é"}},
	}
	for _, c := range cases {
		got := Refs(c.in)
		if got == nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Refs(%q)\n got: %#v\nwant: %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestPlainText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"the sample", sample, strings.Join([]string{
			"Loan service",
			"Intro with entity:lending.loan and a link.",
			"Endpoints",
			"list loans",
			"document POST /loans endpoint:POST /loans",
			"See decision:0007.",
			"Endpoints",
			"Field Type",
			"id entity:lending.loan",
			"a | b [[not:a-ref]]",
			"// [[not:a-ref]]",
			`fmt.Println("hi")`,
			"x := 1",
			"diagram of loans",
			"Setext & <b>raw</b>",
			"Line one line two & three.",
		}, "\n")},
		{"nothing", "", ""},
		{"only markup", "---\n\n> \n\n-\n\n![](/i.png)\n", ""},
		{"inline markup", "*em* **strong** ~~del~~ `code` [link](/x \"title\") <https://example.com> ![alt](/i.png)\n", "em strong del code link https://example.com alt"},
		{"escapes and entities", "\\*a\\* &amp; &lt;b&gt; &copy; &#x27;\n", "*a* & <b> © '"},
		{"it is text, not HTML", "<script>alert(1)</script> & \"quotes\"\n", `<script>alert(1)</script> & "quotes"`},
		{"line breaks in a paragraph are spaces", "one\ntwo  \nthree\\\nfour\n", "one two three four"},
		{"blocks are lines", "# h\n\npara\n\n- a\n- b\n\n  c\n\n> q\n\n1. x\n", "h\npara\na\nb\nc\nq\nx"},
		{"a table is a line per row", "| a | b |\n|---|---|\n| 1 | 2 |\n|   | 4 |\n", "a b\n1 2\n4"},
		{"code keeps its lines, trimmed, without the blank ones", "```\none\n\n  two  \n```\n\n    three\n", "one\ntwo\nthree"},
		{"an entity for a newline does not break a line", "a&#10;&#10;b&#13;c\n\n# d&NewLine;e\n", "a  b c\nd e"},
		{"a task has no checkbox", "- [x] done\n- [ ] open\n", "done\nopen"},
		{"link reference definitions are not text", "[a]: /url \"t\"\n\n[a] text\n", "a text"},
		{"what is not a link stays as written", "[x] [y](z w) [[]]\n", "[x] [y](z w) [[]]"},
		{"a refused link is its text, a refused image its alt text", "[x](javascript:alert(1)) ![y](data:x)\n", "x y"},
	}
	for _, c := range cases {
		if got := PlainText(c.in); got != c.want {
			t.Errorf("%s: PlainText(%q)\n got: %q\nwant: %q", c.name, c.in, got, c.want)
		}
	}
}

// corpus is every document the tests know: the seed of the fuzzer, and the
// input of the tests that hold for any document.
func corpus() []string {
	docs := []string{sample}
	for _, c := range append(renderCases, inputCases...) {
		docs = append(docs, c.in)
	}
	docs = append(docs, xssInputs...)
	for _, src := range pathological(40) {
		docs = append(docs, src)
	}
	return docs
}

func TestEveryDocument(t *testing.T) {
	for _, src := range corpus() {
		checkDocument(t, src)
	}
}

// checkDocument checks what must hold for any input at all: Render gives the
// same well-formed fragment of allowed tags every time, and Headings, Refs and
// PlainText describe the document Render shows.
func checkDocument(t *testing.T, src string) {
	t.Helper()
	out := Render(src)
	if again := Render(src); again != out {
		t.Fatalf("Render(%q) is not stable:\n%q\n%q", src, out, again)
	}
	if !utf8.ValidString(out) {
		t.Fatalf("Render(%q) = %q: not valid UTF-8", src, out)
	}
	if err := checkFragment(out); err != nil {
		t.Fatalf("Render(%q) = %q: %v", src, out, err)
	}

	// Headings: the same levels and ids as the heading tags, in order.
	var rendered []Heading
	var refs []string
	for _, tag := range tagsOf(t, out) {
		if len(tag.name) == 2 && tag.name[0] == 'h' && tag.name[1] != 'r' {
			level, _ := strconv.Atoi(tag.name[1:])
			rendered = append(rendered, Heading{Level: level, ID: tag.attrs[0].value})
		}
		for _, a := range tag.attrs {
			if a.name == "data-ref" {
				refs = append(refs, a.value)
			}
		}
	}
	headings := Headings(src)
	if len(headings) != len(rendered) {
		t.Fatalf("Headings(%q) = %v, but Render has %v", src, headings, rendered)
	}
	seen := map[string]bool{}
	for i, h := range headings {
		if h.Level != rendered[i].Level || h.ID != rendered[i].ID {
			t.Fatalf("Headings(%q)[%d] = %v, but Render has %v", src, i, h, rendered[i])
		}
		if h.ID == "" || seen[h.ID] {
			t.Fatalf("Headings(%q): id %q is empty or not unique", src, h.ID)
		}
		seen[h.ID] = true
		if strings.ContainsAny(h.Text, "\n") || h.Text != strings.TrimSpace(h.Text) {
			t.Fatalf("Headings(%q): text %q is not one trimmed line", src, h.Text)
		}
	}

	// Refs: the targets of the references Render links, in order.
	if got := Refs(src); got == nil || len(got) != len(refs) || (len(refs) > 0 && !reflect.DeepEqual(got, refs)) {
		t.Fatalf("Refs(%q) = %q, but Render has %q", src, got, refs)
	}

	// PlainText: lines of text, none of them empty.
	plain := PlainText(src)
	if !utf8.ValidString(plain) {
		t.Fatalf("PlainText(%q) = %q: not valid UTF-8", src, plain)
	}
	if plain != "" {
		for _, line := range strings.Split(plain, "\n") {
			if strings.TrimSpace(line) == "" {
				t.Fatalf("PlainText(%q) = %q: holds an empty line", src, plain)
			}
		}
	}
	if again := PlainText(src); again != plain {
		t.Fatalf("PlainText(%q) is not stable", src)
	}
}
