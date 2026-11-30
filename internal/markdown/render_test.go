package markdown

import (
	"strings"
	"testing"
)

// lines joins the lines of a document, or of the HTML expected for it. Every
// line ends with a newline, the last one too.
func lines(l ...string) string { return strings.Join(l, "\n") + "\n" }

type renderCase struct {
	name string
	in   string
	want string
}

// renderCases pairs Markdown with the exact HTML Render gives for it, one
// construct of the dialect at a time.
var renderCases = []renderCase{
	// Headings
	{
		name: "ATX headings, levels one to six",
		in: lines(
			`# one`,
			`## two`,
			`### three`,
			`#### four`,
			`##### five`,
			`###### six`,
		),
		want: lines(
			`<h1 id="one">one</h1>`,
			`<h2 id="two">two</h2>`,
			`<h3 id="three">three</h3>`,
			`<h4 id="four">four</h4>`,
			`<h5 id="five">five</h5>`,
			`<h6 id="six">six</h6>`,
		),
	},
	{
		name: "seven hashes are a paragraph",
		in: lines(
			`####### seven`,
		),
		want: lines(
			`<p>####### seven</p>`,
		),
	},
	{
		name: "a heading needs a space after the hashes",
		in: lines(
			`#hashtag`,
		),
		want: lines(
			`<p>#hashtag</p>`,
		),
	},
	{
		name: "closing hashes are dropped",
		in: lines(
			`## title ##`,
			"### title ####   ",
			`# title#`,
		),
		want: lines(
			`<h2 id="title">title</h2>`,
			`<h3 id="title-1">title</h3>`,
			`<h1 id="title-2">title#</h1>`,
		),
	},
	{
		name: "inline markup in a heading, stripped from the id",
		in: lines(
			"# The `Loan` *entity* and [its API](/api) ~~old~~",
		),
		want: lines(
			`<h1 id="the-loan-entity-and-its-api-old">The <code>Loan</code> <em>entity</em> and <a href="/api">its API</a> <del>old</del></h1>`,
		),
	},
	{
		name: "headings with the same text get numbered ids",
		in: lines(
			`# Setup`,
			`## Setup`,
			`### Setup`,
			`# Setup 1`,
		),
		want: lines(
			`<h1 id="setup">Setup</h1>`,
			`<h2 id="setup-1">Setup</h2>`,
			`<h3 id="setup-2">Setup</h3>`,
			`<h1 id="setup-1-1">Setup 1</h1>`,
		),
	},
	{
		name: "unicode letters are kept in ids",
		in: lines(
			`## Größe & Übersicht: Smørrebrød`,
			`## 日本語 の 見出し`,
		),
		want: lines(
			`<h2 id="größe-übersicht-smørrebrød">Größe &amp; Übersicht: Smørrebrød</h2>`,
			`<h2 id="日本語-の-見出し">日本語 の 見出し</h2>`,
		),
	},
	{
		name: "a heading without letters gets a fallback id",
		in: lines(
			`# ---`,
			`#`,
			`# ???`,
		),
		want: lines(
			`<h1 id="section">---</h1>`,
			`<h1 id="section-1"></h1>`,
			`<h1 id="section-2">???</h1>`,
		),
	},
	{
		name: "setext headings",
		in: lines(
			`Title`,
			`=====`,
			``,
			`Sub *title*`,
			`---`,
		),
		want: lines(
			`<h1 id="title">Title</h1>`,
			`<h2 id="sub-title">Sub <em>title</em></h2>`,
		),
	},
	{
		name: "a setext heading may span lines",
		in: lines(
			`Line one`,
			`line two`,
			`===`,
		),
		want: lines(
			`<h1 id="line-one-line-two">Line one`,
			`line two</h1>`,
		),
	},
	{
		name: "a heading interrupts a paragraph",
		in: lines(
			`text`,
			`# heading`,
			`more text`,
		),
		want: lines(
			`<p>text</p>`,
			`<h1 id="heading">heading</h1>`,
			`<p>more text</p>`,
		),
	},
	{
		name: "an escaped hash is no heading",
		in: lines(
			`\# not a heading`,
		),
		want: lines(
			`<p># not a heading</p>`,
		),
	},

	// Paragraphs and line breaks
	{
		name: "paragraphs are separated by blank lines",
		in: lines(
			`one`,
			``,
			`two`,
			``,
			``,
			`three`,
		),
		want: lines(
			`<p>one</p>`,
			`<p>two</p>`,
			`<p>three</p>`,
		),
	},
	{
		name: "a line break inside a paragraph stays a newline",
		in: lines(
			`one`,
			`two`,
		),
		want: lines(
			`<p>one`,
			`two</p>`,
		),
	},
	{
		name: "two trailing spaces make a hard break",
		in: lines(
			"one  ",
			`two`,
			"three     ",
			`four`,
		),
		want: lines(
			`<p>one<br>`,
			`two`,
			`three<br>`,
			`four</p>`,
		),
	},
	{
		name: "a trailing backslash makes a hard break",
		in: lines(
			`one\`,
			`two`,
		),
		want: lines(
			`<p>one<br>`,
			`two</p>`,
		),
	},
	{
		name: "no hard break at the end of a paragraph",
		in: lines(
			"one  ",
			``,
			`two\`,
		),
		want: lines(
			`<p>one</p>`,
			`<p>two\</p>`,
		),
	},
	{
		name: "leading spaces of a paragraph are dropped",
		in: lines(
			`   one`,
			`     two`,
		),
		want: lines(
			`<p>one`,
			`two</p>`,
		),
	},

	// Fenced code
	{
		name: "backtick fence with a language",
		in: lines(
			"```go",
			`func main() {}`,
			"```",
		),
		want: lines(
			`<pre><code class="language-go">func main() {}`,
			`</code></pre>`,
		),
	},
	{
		name: "tilde fence",
		in: lines(
			`~~~`,
			`plain <b>text</b> & more`,
			`~~~`,
		),
		want: lines(
			`<pre><code>plain &lt;b&gt;text&lt;/b&gt; &amp; more`,
			`</code></pre>`,
		),
	},
	{
		name: "only the first word of the info string is the language",
		in: lines(
			"``` python startline=3",
			`print("hi")`,
			"```",
		),
		want: lines(
			`<pre><code class="language-python">print(&quot;hi&quot;)`,
			`</code></pre>`,
		),
	},
	{
		name: "content is escaped and otherwise untouched",
		in: lines(
			"```html",
			`<script>alert("x")</script>`,
			`*not emphasis* [[not:a-ref]] &amp;`,
			"```",
		),
		want: lines(
			`<pre><code class="language-html">&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;`,
			`*not emphasis* [[not:a-ref]] &amp;amp;`,
			`</code></pre>`,
		),
	},
	{
		name: "a longer fence holds a shorter one",
		in: lines(
			"````md",
			"```go",
			`x`,
			"```",
			"````",
		),
		want: lines(
			"<pre><code class=\"language-md\">```go",
			`x`,
			"```",
			`</code></pre>`,
		),
	},
	{
		name: "a tilde fence holds backticks",
		in: lines(
			`~~~`,
			"```",
			`~~~`,
		),
		want: lines(
			"<pre><code>```",
			`</code></pre>`,
		),
	},
	{
		name: "an unclosed fence runs to the end",
		in: lines(
			"```sh",
			`make check`,
			``,
			`still code`,
		),
		want: lines(
			`<pre><code class="language-sh">make check`,
			``,
			`still code`,
			`</code></pre>`,
		),
	},
	{
		name: "a fence needs no blank line before it",
		in: lines(
			`text`,
			"```",
			`code`,
			"```",
			`more`,
		),
		want: lines(
			`<p>text</p>`,
			`<pre><code>code`,
			`</code></pre>`,
			`<p>more</p>`,
		),
	},
	{
		name: "blank lines stay in fenced code",
		in: lines(
			"```",
			``,
			`a`,
			``,
			"```",
		),
		want: lines(
			`<pre><code>`,
			`a`,
			``,
			`</code></pre>`,
		),
	},
	{
		name: "indentation inside a fence is kept",
		in: lines(
			"```",
			`  two`,
			"\ttab",
			"```",
		),
		want: lines(
			`<pre><code>  two`,
			"\ttab",
			`</code></pre>`,
		),
	},
	{
		name: "entities and escapes work in the info string",
		in: lines(
			"``` c\\+\\+&amp;",
			`x`,
			"```",
		),
		want: lines(
			`<pre><code class="language-c++&amp;">x`,
			`</code></pre>`,
		),
	},

	// Indented code
	{
		name: "four spaces make a code block",
		in: lines(
			`    code <here>`,
			`      more`,
			``,
			`text`,
		),
		want: lines(
			`<pre><code>code &lt;here&gt;`,
			`  more`,
			`</code></pre>`,
			`<p>text</p>`,
		),
	},
	{
		name: "blank lines between indented chunks belong to the block",
		in: lines(
			`    one`,
			``,
			`    two`,
		),
		want: lines(
			`<pre><code>one`,
			``,
			`two`,
			`</code></pre>`,
		),
	},
	{
		name: "indented code cannot interrupt a paragraph",
		in: lines(
			`text`,
			`    not code`,
		),
		want: lines(
			`<p>text`,
			`not code</p>`,
		),
	},
	{
		name: "a tab indents like four spaces",
		in: lines(
			"\tcode",
		),
		want: lines(
			`<pre><code>code`,
			`</code></pre>`,
		),
	},

	// Block quotes
	{
		name: "a block quote",
		in: lines(
			`> quoted`,
			`> text`,
		),
		want: lines(
			`<blockquote>`,
			`<p>quoted`,
			`text</p>`,
			`</blockquote>`,
		),
	},
	{
		name: "lazy continuation",
		in: lines(
			`> quoted`,
			`text`,
			`still quoted`,
			``,
			`not quoted`,
		),
		want: lines(
			`<blockquote>`,
			`<p>quoted`,
			`text`,
			`still quoted</p>`,
			`</blockquote>`,
			`<p>not quoted</p>`,
		),
	},
	{
		name: "nested block quotes",
		in: lines(
			`> one`,
			`> > two`,
			`> > > three`,
		),
		want: lines(
			`<blockquote>`,
			`<p>one</p>`,
			`<blockquote>`,
			`<p>two</p>`,
			`<blockquote>`,
			`<p>three</p>`,
			`</blockquote>`,
			`</blockquote>`,
			`</blockquote>`,
		),
	},
	{
		name: "a block quote holds other blocks",
		in: lines(
			`> # Heading`,
			`>`,
			`> - item`,
			`> - item`,
			`>`,
			"> ```",
			`> code`,
			"> ```",
			`>`,
			`> ---`,
		),
		want: lines(
			`<blockquote>`,
			`<h1 id="heading">Heading</h1>`,
			`<ul>`,
			`<li>item</li>`,
			`<li>item</li>`,
			`</ul>`,
			`<pre><code>code`,
			`</code></pre>`,
			`<hr>`,
			`</blockquote>`,
		),
	},
	{
		name: "a blank line ends a block quote",
		in: lines(
			`> one`,
			``,
			`> two`,
		),
		want: lines(
			`<blockquote>`,
			`<p>one</p>`,
			`</blockquote>`,
			`<blockquote>`,
			`<p>two</p>`,
			`</blockquote>`,
		),
	},
	{
		name: "the space after the marker is optional",
		in: lines(
			`>one`,
			`>`,
			`>two`,
		),
		want: lines(
			`<blockquote>`,
			`<p>one</p>`,
			`<p>two</p>`,
			`</blockquote>`,
		),
	},
	{
		name: "a block quote interrupts a paragraph",
		in: lines(
			`text`,
			`> quote`,
		),
		want: lines(
			`<p>text</p>`,
			`<blockquote>`,
			`<p>quote</p>`,
			`</blockquote>`,
		),
	},

	// Bullet lists
	{
		name: "a tight bullet list",
		in: lines(
			`- one`,
			`- two`,
			`- three`,
		),
		want: lines(
			`<ul>`,
			`<li>one</li>`,
			`<li>two</li>`,
			`<li>three</li>`,
			`</ul>`,
		),
	},
	{
		name: "a loose bullet list",
		in: lines(
			`- one`,
			``,
			`- two`,
			`- three`,
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>one</p>`,
			`</li>`,
			`<li>`,
			`<p>two</p>`,
			`</li>`,
			`<li>`,
			`<p>three</p>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "every marker makes its own list",
		in: lines(
			`- a`,
			`* b`,
			`+ c`,
		),
		want: lines(
			`<ul>`,
			`<li>a</li>`,
			`</ul>`,
			`<ul>`,
			`<li>b</li>`,
			`</ul>`,
			`<ul>`,
			`<li>c</li>`,
			`</ul>`,
		),
	},
	{
		name: "nested by indentation",
		in: lines(
			`- one`,
			`  - two`,
			`    - three`,
			`      - four`,
			`  - two again`,
			`- one again`,
		),
		want: lines(
			`<ul>`,
			`<li>one`,
			`<ul>`,
			`<li>two`,
			`<ul>`,
			`<li>three`,
			`<ul>`,
			`<li>four</li>`,
			`</ul>`,
			`</li>`,
			`</ul>`,
			`</li>`,
			`<li>two again</li>`,
			`</ul>`,
			`</li>`,
			`<li>one again</li>`,
			`</ul>`,
		),
	},
	{
		name: "an item with several paragraphs",
		in: lines(
			`- first`,
			``,
			`  second`,
			``,
			`  third`,
			`- next`,
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>first</p>`,
			`<p>second</p>`,
			`<p>third</p>`,
			`</li>`,
			`<li>`,
			`<p>next</p>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "an item with a quote and a code block",
		in: lines(
			`- item`,
			``,
			`  > quote`,
			``,
			`      indented code`,
			``,
			"  ```",
			`  fenced`,
			"  ```",
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>item</p>`,
			`<blockquote>`,
			`<p>quote</p>`,
			`</blockquote>`,
			`<pre><code>indented code`,
			`</code></pre>`,
			`<pre><code>fenced`,
			`</code></pre>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "nested lists with code blocks inside",
		in: lines(
			`1. Install`,
			``,
			"   ```sh",
			`   make up`,
			"   ```",
			``,
			`2. Configure`,
			`   - set the port`,
			``,
			"     ```ini",
			`     port = 8080`,
			``,
			`     debug = true`,
			"     ```",
			``,
			`   - restart`,
			`3. Done`,
		),
		want: lines(
			`<ol>`,
			`<li>`,
			`<p>Install</p>`,
			`<pre><code class="language-sh">make up`,
			`</code></pre>`,
			`</li>`,
			`<li>`,
			`<p>Configure</p>`,
			`<ul>`,
			`<li>`,
			`<p>set the port</p>`,
			`<pre><code class="language-ini">port = 8080`,
			``,
			`debug = true`,
			`</code></pre>`,
			`</li>`,
			`<li>`,
			`<p>restart</p>`,
			`</li>`,
			`</ul>`,
			`</li>`,
			`<li>`,
			`<p>Done</p>`,
			`</li>`,
			`</ol>`,
		),
	},
	{
		name: "a tight list with a fenced block in an item",
		in: lines(
			`- step`,
			"  ```",
			`  code`,
			"  ```",
			`- next`,
		),
		want: lines(
			`<ul>`,
			`<li>step`,
			`<pre><code>code`,
			`</code></pre>`,
			`</li>`,
			`<li>next</li>`,
			`</ul>`,
		),
	},
	{
		name: "a tight list inside a loose one",
		in: lines(
			`- a`,
			`  - x`,
			`  - y`,
			``,
			`- b`,
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>a</p>`,
			`<ul>`,
			`<li>x</li>`,
			`<li>y</li>`,
			`</ul>`,
			`</li>`,
			`<li>`,
			`<p>b</p>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "a loose list inside a tight one",
		in: lines(
			`- a`,
			`  - x`,
			``,
			`  - y`,
			`- b`,
		),
		want: lines(
			`<ul>`,
			`<li>a`,
			`<ul>`,
			`<li>`,
			`<p>x</p>`,
			`</li>`,
			`<li>`,
			`<p>y</p>`,
			`</li>`,
			`</ul>`,
			`</li>`,
			`<li>b</li>`,
			`</ul>`,
		),
	},
	{
		name: "a list interrupted by a paragraph",
		in: lines(
			`- one`,
			`- two`,
			``,
			`A paragraph ends the list.`,
			``,
			`- a new list`,
		),
		want: lines(
			`<ul>`,
			`<li>one</li>`,
			`<li>two</li>`,
			`</ul>`,
			`<p>A paragraph ends the list.</p>`,
			`<ul>`,
			`<li>a new list</li>`,
			`</ul>`,
		),
	},
	{
		name: "a line that is not indented continues the last item",
		in: lines(
			`- one`,
			`- two`,
			`lazy line`,
		),
		want: lines(
			`<ul>`,
			`<li>one</li>`,
			`<li>two`,
			`lazy line</li>`,
			`</ul>`,
		),
	},
	{
		name: "a bullet list interrupts a paragraph",
		in: lines(
			`text`,
			`- item`,
		),
		want: lines(
			`<p>text</p>`,
			`<ul>`,
			`<li>item</li>`,
			`</ul>`,
		),
	},
	{
		name: "empty items",
		in: lines(
			`- one`,
			`-`,
			`- three`,
		),
		want: lines(
			`<ul>`,
			`<li>one</li>`,
			`<li></li>`,
			`<li>three</li>`,
			`</ul>`,
		),
	},
	{
		name: "a list ends at a thematic break",
		in: lines(
			`- one`,
			`***`,
			`- two`,
		),
		want: lines(
			`<ul>`,
			`<li>one</li>`,
			`</ul>`,
			`<hr>`,
			`<ul>`,
			`<li>two</li>`,
			`</ul>`,
		),
	},
	{
		name: "content sits where the first text of the item starts",
		in: lines(
			`-    wide`,
			`     same item`,
			``,
			`  not the item`,
		),
		want: lines(
			`<ul>`,
			`<li>wide`,
			`same item</li>`,
			`</ul>`,
			`<p>not the item</p>`,
		),
	},
	{
		name: "lists in a block quote",
		in: lines(
			`> - one`,
			`>   - two`,
			`> - three`,
		),
		want: lines(
			`<blockquote>`,
			`<ul>`,
			`<li>one`,
			`<ul>`,
			`<li>two</li>`,
			`</ul>`,
			`</li>`,
			`<li>three</li>`,
			`</ul>`,
			`</blockquote>`,
		),
	},

	// Ordered lists
	{
		name: "an ordered list",
		in: lines(
			`1. one`,
			`2. two`,
			`3. three`,
		),
		want: lines(
			`<ol>`,
			`<li>one</li>`,
			`<li>two</li>`,
			`<li>three</li>`,
			`</ol>`,
		),
	},
	{
		name: "the start number is kept when it is not one",
		in: lines(
			`7. seven`,
			`8. eight`,
		),
		want: lines(
			`<ol start="7">`,
			`<li>seven</li>`,
			`<li>eight</li>`,
			`</ol>`,
		),
	},
	{
		name: "a parenthesis works as the delimiter",
		in: lines(
			`1) one`,
			`2) two`,
		),
		want: lines(
			`<ol>`,
			`<li>one</li>`,
			`<li>two</li>`,
			`</ol>`,
		),
	},
	{
		name: "a different delimiter starts a new list",
		in: lines(
			`1. one`,
			`2) two`,
		),
		want: lines(
			`<ol>`,
			`<li>one</li>`,
			`</ol>`,
			`<ol start="2">`,
			`<li>two</li>`,
			`</ol>`,
		),
	},
	{
		name: "only the first number counts",
		in: lines(
			`3. a`,
			`1. b`,
			`1. c`,
		),
		want: lines(
			`<ol start="3">`,
			`<li>a</li>`,
			`<li>b</li>`,
			`<li>c</li>`,
			`</ol>`,
		),
	},
	{
		name: "zero and leading zeros",
		in: lines(
			`0. zero`,
			``,
			`003. three`,
		),
		want: lines(
			`<ol start="0">`,
			`<li>`,
			`<p>zero</p>`,
			`</li>`,
			`<li>`,
			`<p>three</p>`,
			`</li>`,
			`</ol>`,
		),
	},
	{
		name: "nested ordered and bullet lists",
		in: lines(
			`1. one`,
			`   - a`,
			`   - b`,
			`2. two`,
			`   1. x`,
			`   2. y`,
		),
		want: lines(
			`<ol>`,
			`<li>one`,
			`<ul>`,
			`<li>a</li>`,
			`<li>b</li>`,
			`</ul>`,
			`</li>`,
			`<li>two`,
			`<ol>`,
			`<li>x</li>`,
			`<li>y</li>`,
			`</ol>`,
			`</li>`,
			`</ol>`,
		),
	},
	{
		name: "an ordered list interrupts a paragraph only when it starts at one",
		in: lines(
			`The answer is`,
			`42. Not a list.`,
			``,
			`The steps are`,
			`1. A list.`,
		),
		want: lines(
			`<p>The answer is`,
			`42. Not a list.</p>`,
			`<p>The steps are</p>`,
			`<ol>`,
			`<li>A list.</li>`,
			`</ol>`,
		),
	},
	{
		name: "ten digits are no list marker",
		in: lines(
			`1234567890. text`,
		),
		want: lines(
			`<p>1234567890. text</p>`,
		),
	},

	// Task lists
	{
		name: "open and done tasks",
		in: lines(
			`- [ ] open`,
			`- [x] done`,
			`- [X] also done`,
		),
		want: lines(
			`<ul>`,
			`<li class="task"><input type="checkbox" disabled> open</li>`,
			`<li class="task"><input type="checkbox" disabled checked> done</li>`,
			`<li class="task"><input type="checkbox" disabled checked> also done</li>`,
			`</ul>`,
		),
	},
	{
		name: "tasks in a loose list",
		in: lines(
			`- [ ] open`,
			``,
			`- [x] done`,
		),
		want: lines(
			`<ul>`,
			`<li class="task">`,
			`<p><input type="checkbox" disabled> open</p>`,
			`</li>`,
			`<li class="task">`,
			`<p><input type="checkbox" disabled checked> done</p>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "nested tasks",
		in: lines(
			`- [ ] parent`,
			`  - [x] child`,
			`  - plain child`,
		),
		want: lines(
			`<ul>`,
			`<li class="task"><input type="checkbox" disabled> parent`,
			`<ul>`,
			`<li class="task"><input type="checkbox" disabled checked> child</li>`,
			`<li>plain child</li>`,
			`</ul>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "tasks in an ordered list",
		in: lines(
			`1. [x] first`,
			`2. [ ] second`,
		),
		want: lines(
			`<ol>`,
			`<li class="task"><input type="checkbox" disabled checked> first</li>`,
			`<li class="task"><input type="checkbox" disabled> second</li>`,
			`</ol>`,
		),
	},
	{
		name: "a task with inline markup",
		in: lines(
			"- [ ] review **[[decision:0007]]** and `code`",
		),
		want: lines(
			`<ul>`,
			`<li class="task"><input type="checkbox" disabled> review <strong><a class="ref" data-ref="decision:0007" href="#/ref/decision:0007">decision:0007</a></strong> and <code>code</code></li>`,
			`</ul>`,
		),
	},
	{
		name: "not tasks",
		in: lines(
			`- [] no space`,
			`- [ ]no space after`,
			`- [y] wrong letter`,
			`- text [ ] later`,
			``,
			`[ ] not in a list`,
		),
		want: lines(
			`<ul>`,
			`<li>[] no space</li>`,
			`<li>[ ]no space after</li>`,
			`<li>[y] wrong letter</li>`,
			`<li>text [ ] later</li>`,
			`</ul>`,
			`<p>[ ] not in a list</p>`,
		),
	},
	{
		name: "an empty task",
		in: lines(
			`- [ ]`,
		),
		want: lines(
			`<ul>`,
			`<li class="task"><input type="checkbox" disabled> </li>`,
			`</ul>`,
		),
	},

	// Tables
	{
		name: "a table",
		in: lines(
			`| Name | Type |`,
			`|------|------|`,
			`| id   | uuid |`,
			`| name | text |`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>Name</th>`,
			`<th>Type</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>id</td>`,
			`<td>uuid</td>`,
			`</tr>`,
			`<tr>`,
			`<td>name</td>`,
			`<td>text</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "alignment",
		in: lines(
			`| left | center | right | none |`,
			`|:-----|:------:|------:|------|`,
			`| a    | b      | c     | d    |`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th style="text-align:left">left</th>`,
			`<th style="text-align:center">center</th>`,
			`<th style="text-align:right">right</th>`,
			`<th>none</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td style="text-align:left">a</td>`,
			`<td style="text-align:center">b</td>`,
			`<td style="text-align:right">c</td>`,
			`<td>d</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "the outer pipes are optional",
		in: lines(
			`Name | Type`,
			`--- | ---`,
			`id | uuid`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>Name</th>`,
			`<th>Type</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>id</td>`,
			`<td>uuid</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "inline markup in cells",
		in: lines(
			`| a | b |`,
			`|---|---|`,
			"| **bold** | `code` |",
			`| [link](/x) | *em* ~~del~~ |`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`<th>b</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td><strong>bold</strong></td>`,
			`<td><code>code</code></td>`,
			`</tr>`,
			`<tr>`,
			`<td><a href="/x">link</a></td>`,
			`<td><em>em</em> <del>del</del></td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "escaped pipes",
		in: lines(
			`| expr | note |`,
			`|------|------|`,
			"| `a \\| b` | a \\| b |",
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>expr</th>`,
			`<th>note</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td><code>a | b</code></td>`,
			`<td>a | b</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "a table directly after a paragraph",
		in: lines(
			`The fields are:`,
			`| Name | Type |`,
			`|------|------|`,
			`| id   | uuid |`,
		),
		want: lines(
			`<p>The fields are:</p>`,
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>Name</th>`,
			`<th>Type</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>id</td>`,
			`<td>uuid</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "short rows are padded and long rows cut",
		in: lines(
			`| a | b | c |`,
			`|---|---|---|`,
			`| 1 |`,
			`| 1 | 2 | 3 | 4 |`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`<th>b</th>`,
			`<th>c</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>1</td>`,
			`<td></td>`,
			`<td></td>`,
			`</tr>`,
			`<tr>`,
			`<td>1</td>`,
			`<td>2</td>`,
			`<td>3</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "a table without rows has no body",
		in: lines(
			`| a | b |`,
			`|---|---|`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`<th>b</th>`,
			`</tr>`,
			`</thead>`,
			`</table>`,
		),
	},
	{
		name: "a blank line ends a table",
		in: lines(
			`| a |`,
			`|---|`,
			`| 1 |`,
			``,
			`text`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>1</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
			`<p>text</p>`,
		),
	},
	{
		name: "another block ends a table",
		in: lines(
			`| a |`,
			`|---|`,
			`| 1 |`,
			`> quote`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>1</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
			`<blockquote>`,
			`<p>quote</p>`,
			`</blockquote>`,
		),
	},
	{
		name: "a paragraph line is one more row",
		in: lines(
			`| a | b |`,
			`|---|---|`,
			`| 1 | 2 |`,
			`text`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`<th>b</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>1</td>`,
			`<td>2</td>`,
			`</tr>`,
			`<tr>`,
			`<td>text</td>`,
			`<td></td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "the delimiter row must match the header",
		in: lines(
			`| a | b |`,
			`|---|`,
			`| 1 | 2 |`,
		),
		want: lines(
			`<p>| a | b |`,
			`|---|`,
			`| 1 | 2 |</p>`,
		),
	},
	{
		name: "a table in a list item and in a block quote",
		in: lines(
			`- item`,
			``,
			`  | a |`,
			`  |---|`,
			`  | 1 |`,
			``,
			`> | b |`,
			`> |:-:|`,
			`> | 2 |`,
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>item</p>`,
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td>1</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
			`</li>`,
			`</ul>`,
			`<blockquote>`,
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th style="text-align:center">b</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td style="text-align:center">2</td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
			`</blockquote>`,
		),
	},
	{
		name: "empty cells",
		in: lines(
			`| a | b |`,
			`|---|---|`,
			`|   | 2 |`,
			`| 1 |   |`,
		),
		want: lines(
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>a</th>`,
			`<th>b</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td></td>`,
			`<td>2</td>`,
			`</tr>`,
			`<tr>`,
			`<td>1</td>`,
			`<td></td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},

	// Thematic breaks
	{
		name: "three or more of the same character",
		in: lines(
			`---`,
			`***`,
			`___`,
			`- - -`,
			`*  *  *`,
			`__________`,
		),
		want: lines(
			`<hr>`,
			`<hr>`,
			`<hr>`,
			`<hr>`,
			`<hr>`,
			`<hr>`,
		),
	},
	{
		name: "fewer than three, or mixed, are text",
		in: lines(
			`--`,
			``,
			`**`,
			``,
			`-*-`,
		),
		want: lines(
			`<p>--</p>`,
			`<p>**</p>`,
			`<p>-*-</p>`,
		),
	},
	{
		name: "a thematic break interrupts a paragraph, dashes make a heading",
		in: lines(
			`one`,
			`***`,
			`two`,
			`---`,
		),
		want: lines(
			`<p>one</p>`,
			`<hr>`,
			`<h2 id="two">two</h2>`,
		),
	},

	// Code spans
	{
		name: "a code span",
		in: lines(
			"Use `make check` here.",
		),
		want: lines(
			`<p>Use <code>make check</code> here.</p>`,
		),
	},
	{
		name: "double backticks hold a single one",
		in: lines(
			"``a ` b`` and `` ` `` and ` `` `",
		),
		want: lines(
			"<p><code>a ` b</code> and <code>`</code> and <code>``</code></p>",
		),
	},
	{
		name: "one space is stripped from each side",
		in: lines(
			"`  two  ` and ` a ` and ` `",
		),
		want: lines(
			`<p><code> two </code> and <code>a</code> and <code> </code></p>`,
		),
	},
	{
		name: "a span needs a closing run of the same length",
		in: lines(
			"`one ``two` three`` and ```unclosed",
		),
		want: lines(
			"<p><code>one ``two</code> three`` and ```unclosed</p>",
		),
	},
	{
		name: "a backslash does not escape inside a code span",
		in: lines(
			"`a\\`b`",
		),
		want: lines(
			"<p><code>a\\</code>b`</p>",
		),
	},
	{
		name: "markup inside a code span is text",
		in: lines(
			"`*a* <b> [x](y) &amp; [[r]]`",
		),
		want: lines(
			`<p><code>*a* &lt;b&gt; [x](y) &amp;amp; [[r]]</code></p>`,
		),
	},
	{
		name: "a code span may cross a line break",
		in: lines(
			"`one",
			"two`",
		),
		want: lines(
			`<p><code>one two</code></p>`,
		),
	},

	// Emphasis
	{
		name: "emphasis and strong",
		in: lines(
			`*em* _em_ **strong** __strong__`,
		),
		want: lines(
			`<p><em>em</em> <em>em</em> <strong>strong</strong> <strong>strong</strong></p>`,
		),
	},
	{
		name: "underscores inside words are literal",
		in: lines(
			`snake_case_words, a_b_c and _private`,
		),
		want: lines(
			`<p>snake_case_words, a_b_c and _private</p>`,
		),
	},
	{
		name: "asterisks in arithmetic are literal",
		in: lines(
			`2*3*4 = 24 and 2 * 3 * 4 and 2*x*4 and x**2 + y**2`,
		),
		want: lines(
			`<p>2*3*4 = 24 and 2 * 3 * 4 and 2*x*4 and x**2 + y**2</p>`,
		),
	},
	{
		name: "asterisks inside words do emphasise",
		in: lines(
			`un*frigging*believable`,
		),
		want: lines(
			`<p>un<em>frigging</em>believable</p>`,
		),
	},
	{
		name: "three delimiters nest both",
		in: lines(
			`***both*** ___both___ ***a** b* ***a* b**`,
		),
		want: lines(
			`<p><em><strong>both</strong></em> <em><strong>both</strong></em> <em><strong>a</strong> b</em> <strong><em>a</em> b</strong></p>`,
		),
	},
	{
		name: "nested emphasis",
		in: lines(
			`**strong with *em* inside** and *em with **strong** inside*`,
		),
		want: lines(
			`<p><strong>strong with <em>em</em> inside</strong> and <em>em with <strong>strong</strong> inside</em></p>`,
		),
	},
	{
		name: "unmatched markers stay literal",
		in: lines(
			`*closed* but **never closed, _nor this, and a lone * star`,
		),
		want: lines(
			`<p><em>closed</em> but **never closed, _nor this, and a lone * star</p>`,
		),
	},
	{
		name: "delimiters next to spaces do not open or close",
		in: lines(
			`a * not em * and ** not strong ** and _ no _`,
		),
		want: lines(
			`<p>a * not em * and ** not strong ** and _ no _</p>`,
		),
	},
	{
		name: "emphasis next to punctuation",
		in: lines(
			`*(em)* "*em*" _(em)_. **"strong"**`,
		),
		want: lines(
			`<p><em>(em)</em> &quot;<em>em</em>&quot; <em>(em)</em>. <strong>&quot;strong&quot;</strong></p>`,
		),
	},
	{
		name: "openers and closers of different length",
		in: lines(
			`**a*`,
			``,
			`*a**`,
			``,
			`**a***`,
			``,
			`****a****`,
		),
		want: lines(
			`<p>*<em>a</em></p>`,
			`<p><em>a</em>*</p>`,
			`<p><strong>a</strong>*</p>`,
			`<p><strong><strong>a</strong></strong></p>`,
		),
	},
	{
		name: "emphasis across a line break",
		in: lines(
			`*one`,
			`two*`,
		),
		want: lines(
			`<p><em>one`,
			`two</em></p>`,
		),
	},
	{
		name: "emphasis cannot cross a link",
		in: lines(
			`*a [b*](c) and [*a](b)*`,
		),
		want: lines(
			`<p><em>a <a href="c">b*</a> and <a href="b">*a</a></em></p>`,
		),
	},

	// Strikethrough
	{
		name: "strikethrough with one or two tildes",
		in: lines(
			`~~gone~~ and ~also gone~`,
		),
		want: lines(
			`<p><del>gone</del> and <del>also gone</del></p>`,
		),
	},
	{
		name: "other counts are literal",
		in: lines(
			`a ~~~no~~~`,
			``,
			`~~no~`,
			``,
			`~no~~`,
		),
		want: lines(
			`<p>a ~~~no~~~</p>`,
			`<p>~~no~</p>`,
			`<p>~no~~</p>`,
		),
	},
	{
		name: "strikethrough with emphasis",
		in: lines(
			`~~**both**~~ and **~~both~~** and *a ~~b* c~~`,
		),
		want: lines(
			`<p><del><strong>both</strong></del> and <strong><del>both</del></strong> and <em>a ~~b</em> c~~</p>`,
		),
	},
	{
		name: "tildes next to spaces",
		in: lines(
			`~~ no ~~ and 5 ~ 6 ~ 7`,
		),
		want: lines(
			`<p>~~ no ~~ and 5 ~ 6 ~ 7</p>`,
		),
	},

	// Links
	{
		name: "an inline link",
		in: lines(
			`[text](/path)`,
		),
		want: lines(
			`<p><a href="/path">text</a></p>`,
		),
	},
	{
		name: "a link with a title",
		in: lines(
			`[a](/x "double") [b](/x 'single') [c](/x (parens))`,
		),
		want: lines(
			`<p><a href="/x" title="double">a</a> <a href="/x" title="single">b</a> <a href="/x" title="parens">c</a></p>`,
		),
	},
	{
		name: "a destination in angle brackets may hold spaces",
		in: lines(
			`[text](</my docs/page one.md> "title")`,
		),
		want: lines(
			`<p><a href="/my%20docs/page%20one.md" title="title">text</a></p>`,
		),
	},
	{
		name: "parentheses in a destination",
		in: lines(
			`[a](/wiki/Foo_(bar)) [b](/x\(y) [c](</x(y>) [d](/a(b(c))d)`,
		),
		want: lines(
			`<p><a href="/wiki/Foo_(bar)">a</a> <a href="/x(y">b</a> <a href="/x(y">c</a> <a href="/a(b(c))d">d</a></p>`,
		),
	},
	{
		name: "unbalanced parentheses end the destination early or break the link",
		in: lines(
			`[a](/x(y) [b](/x)y)`,
		),
		want: lines(
			`<p>[a](/x(y) <a href="/x">b</a>y)</p>`,
		),
	},
	{
		name: "brackets in link text",
		in: lines(
			`[a [b] c](/x) [a \] b](/x) [a \[ b](/x) [a ] b](/x)`,
		),
		want: lines(
			`<p><a href="/x">a [b] c</a> <a href="/x">a ] b</a> <a href="/x">a [ b</a> [a ] b](/x)</p>`,
		),
	},
	{
		name: "markup in link text",
		in: lines(
			"[**bold** `code` *em*](/x)",
		),
		want: lines(
			`<p><a href="/x"><strong>bold</strong> <code>code</code> <em>em</em></a></p>`,
		),
	},
	{
		name: "an empty destination and an empty text",
		in: lines(
			`[text]() [](/x)`,
		),
		want: lines(
			`<p><a href="">text</a> <a href="/x"></a></p>`,
		),
	},
	{
		name: "a link to another site gets rel",
		in: lines(
			`[a](https://example.com) [b](http://example.com/x?y=1&z=2) [c](//example.com/x)`,
		),
		want: lines(
			`<p><a href="https://example.com" rel="noopener noreferrer">a</a> <a href="http://example.com/x?y=1&amp;z=2" rel="noopener noreferrer">b</a> <a href="//example.com/x" rel="noopener noreferrer">c</a></p>`,
		),
	},
	{
		name: "relative links, fragments and mail",
		in: lines(
			`[a](page.md) [b](../up/page.md#part) [c](#part) [d](?q=1) [e](mailto:a@b.example)`,
		),
		want: lines(
			`<p><a href="page.md">a</a> <a href="../up/page.md#part">b</a> <a href="#part">c</a> <a href="?q=1">d</a> <a href="mailto:a@b.example">e</a></p>`,
		),
	},
	{
		name: "special characters in a destination are encoded",
		in: lines(
			`[a](/a b) [a](</a b"c>) [a](/ä?x=ö) [a](/100%) [a](/a%20b)`,
		),
		want: lines(
			`<p>[a](/a b) <a href="/a%20b%22c">a</a> <a href="/%C3%A4?x=%C3%B6">a</a> <a href="/100%25">a</a> <a href="/a%20b">a</a></p>`,
		),
	},
	{
		name: "no space between text and destination",
		in: lines(
			`[text] (/x)`,
		),
		want: lines(
			`<p>[text] (/x)</p>`,
		),
	},
	{
		name: "a link in a link: the inner one wins",
		in: lines(
			`[outer [inner](/in) text](/out)`,
		),
		want: lines(
			`<p>[outer <a href="/in">inner</a> text](/out)</p>`,
		),
	},
	{
		name: "an image in a link",
		in: lines(
			`[![logo](/logo.png)](/home)`,
		),
		want: lines(
			`<p><a href="/home"><img src="/logo.png" alt="logo" loading="lazy"></a></p>`,
		),
	},
	{
		name: "reference links",
		in: lines(
			`[full][ref], [collapsed][], [shortcut] and [Case][REF].`,
			``,
			`[ref]: /ref-url "Ref title"`,
			`[collapsed]: </collapsed url>`,
			`[shortcut]: /shortcut 'short'`,
		),
		want: lines(
			`<p><a href="/ref-url" title="Ref title">full</a>, <a href="/collapsed%20url">collapsed</a>, <a href="/shortcut" title="short">shortcut</a> and <a href="/ref-url" title="Ref title">Case</a>.</p>`,
		),
	},
	{
		name: "a reference that is not defined stays as written",
		in: lines(
			`[text][nope] and [nope] and [nope][]`,
		),
		want: lines(
			`<p>[text][nope] and [nope] and [nope][]</p>`,
		),
	},
	{
		name: "the first definition wins",
		in: lines(
			`[a]`,
			``,
			`[a]: /first`,
			`[a]: /second`,
		),
		want: lines(
			`<p><a href="/first">a</a></p>`,
		),
	},
	{
		name: "a definition may have its title on the next line",
		in: lines(
			`[a]: /url`,
			`  "title"`,
			``,
			`[a]`,
		),
		want: lines(
			`<p><a href="/url" title="title">a</a></p>`,
		),
	},
	{
		name: "a definition is not a paragraph",
		in: lines(
			`[a]: /url`,
			``,
			`text`,
		),
		want: lines(
			`<p>text</p>`,
		),
	},
	{
		name: "a definition cannot interrupt a paragraph",
		in: lines(
			`text`,
			`[a]: /url`,
			``,
			`[a]`,
		),
		want: lines(
			`<p>text`,
			`[a]: /url</p>`,
			`<p>[a]</p>`,
		),
	},
	{
		name: "a link whose text is a URL",
		in: lines(
			`[https://example.com/a](https://example.com/b)`,
		),
		want: lines(
			`<p><a href="https://example.com/b" rel="noopener noreferrer">https://example.com/a</a></p>`,
		),
	},

	// Autolinks
	{
		name: "autolinks in angle brackets",
		in: lines(
			`<https://example.com/a?b=c&d=e> and <a@b.example>`,
		),
		want: lines(
			`<p><a href="https://example.com/a?b=c&amp;d=e" rel="noopener noreferrer">https://example.com/a?b=c&amp;d=e</a> and <a href="mailto:a@b.example">a@b.example</a></p>`,
		),
	},
	{
		name: "other schemes are not links",
		in: lines(
			`<ftp://example.com> <irc://x/y> <host:8080>`,
		),
		want: lines(
			`<p>&lt;ftp://example.com&gt; &lt;irc://x/y&gt; &lt;host:8080&gt;</p>`,
		),
	},
	{
		name: "what is not an autolink is text",
		in: lines(
			`<https://example.com/a b> <not a link> <@>`,
		),
		want: lines(
			`<p>&lt;<a href="https://example.com/a" rel="noopener noreferrer">https://example.com/a</a> b&gt; &lt;not a link&gt; &lt;@&gt;</p>`,
		),
	},
	{
		name: "bare URLs become links",
		in: lines(
			`See https://example.com/docs and http://example.org.`,
		),
		want: lines(
			`<p>See <a href="https://example.com/docs" rel="noopener noreferrer">https://example.com/docs</a> and <a href="http://example.org" rel="noopener noreferrer">http://example.org</a>.</p>`,
		),
	},
	{
		name: "trailing punctuation is left out of a bare URL",
		in: lines(
			`https://example.com. https://example.com, https://example.com! https://example.com? https://example.com: https://example.com; (https://example.com)`,
		),
		want: lines(
			`<p><a href="https://example.com" rel="noopener noreferrer">https://example.com</a>. <a href="https://example.com" rel="noopener noreferrer">https://example.com</a>, <a href="https://example.com" rel="noopener noreferrer">https://example.com</a>! <a href="https://example.com" rel="noopener noreferrer">https://example.com</a>? <a href="https://example.com" rel="noopener noreferrer">https://example.com</a>: <a href="https://example.com" rel="noopener noreferrer">https://example.com</a>; (<a href="https://example.com" rel="noopener noreferrer">https://example.com</a>)</p>`,
		),
	},
	{
		name: "balanced parentheses stay in a bare URL",
		in: lines(
			`https://en.wikipedia.org/wiki/Go_(game) and (https://en.wikipedia.org/wiki/Go_(game))`,
		),
		want: lines(
			`<p><a href="https://en.wikipedia.org/wiki/Go_(game)" rel="noopener noreferrer">https://en.wikipedia.org/wiki/Go_(game)</a> and (<a href="https://en.wikipedia.org/wiki/Go_(game)" rel="noopener noreferrer">https://en.wikipedia.org/wiki/Go_(game)</a>)</p>`,
		),
	},
	{
		name: "bare URLs in emphasis",
		in: lines(
			`*https://example.com/a* **https://example.com/b** ~~https://example.com/c~~`,
		),
		want: lines(
			`<p><em><a href="https://example.com/a" rel="noopener noreferrer">https://example.com/a</a></em> <strong><a href="https://example.com/b" rel="noopener noreferrer">https://example.com/b</a></strong> <del><a href="https://example.com/c" rel="noopener noreferrer">https://example.com/c</a></del></p>`,
		),
	},
	{
		name: "underscores in a bare URL are no emphasis",
		in: lines(
			`https://example.com/a_b_c and _https://example.com/d_e_`,
		),
		want: lines(
			`<p><a href="https://example.com/a_b_c" rel="noopener noreferrer">https://example.com/a_b_c</a> and <em><a href="https://example.com/d_e" rel="noopener noreferrer">https://example.com/d_e</a></em></p>`,
		),
	},
	{
		name: "not bare URLs",
		in: lines(
			`xhttp://example.com https:// http://a_b.example www.example.com user@example.com`,
		),
		want: lines(
			`<p>xhttp://example.com https:// http://a_b.example www.example.com user@example.com</p>`,
		),
	},
	{
		name: "a bare URL in code is code",
		in: lines(
			"`https://example.com` and",
			``,
			`    https://example.com`,
		),
		want: lines(
			`<p><code>https://example.com</code> and</p>`,
			`<pre><code>https://example.com`,
			`</code></pre>`,
		),
	},
	{
		name: "an entity at the end of a bare URL is left out",
		in: lines(
			`https://example.com/a&amp; and https://example.com/?a=1&amp;b=2`,
		),
		want: lines(
			`<p><a href="https://example.com/a" rel="noopener noreferrer">https://example.com/a</a>&amp; and <a href="https://example.com/?a=1&amp;b=2" rel="noopener noreferrer">https://example.com/?a=1&amp;b=2</a></p>`,
		),
	},

	// Images
	{
		name: "an image",
		in: lines(
			`![a diagram](/img/diagram.png)`,
		),
		want: lines(
			`<p><img src="/img/diagram.png" alt="a diagram" loading="lazy"></p>`,
		),
	},
	{
		name: "an image with a title",
		in: lines(
			`![alt](/a.png "Title")`,
		),
		want: lines(
			`<p><img src="/a.png" alt="alt" title="Title" loading="lazy"></p>`,
		),
	},
	{
		name: "markup in alt text is dropped",
		in: lines(
			"![**bold** `code` [link](/x) ![inner](/y.png)](/a.png)",
		),
		want: lines(
			`<p><img src="/a.png" alt="bold code link inner" loading="lazy"></p>`,
		),
	},
	{
		name: "reference images",
		in: lines(
			`![full][img] ![img][] ![img]`,
			``,
			`[img]: /a.png "T"`,
		),
		want: lines(
			`<p><img src="/a.png" alt="full" title="T" loading="lazy"> <img src="/a.png" alt="img" title="T" loading="lazy"> <img src="/a.png" alt="img" title="T" loading="lazy"></p>`,
		),
	},
	{
		name: "an image to another site",
		in: lines(
			`![a](https://example.com/a.png)`,
		),
		want: lines(
			`<p><img src="https://example.com/a.png" alt="a" loading="lazy"></p>`,
		),
	},
	{
		name: "an empty alt text",
		in: lines(
			`![](/a.png)`,
		),
		want: lines(
			`<p><img src="/a.png" alt="" loading="lazy"></p>`,
		),
	},
	{
		name: "an exclamation mark alone is text",
		in: lines(
			`Hello! [link](/x) and !not an image`,
		),
		want: lines(
			`<p>Hello! <a href="/x">link</a> and !not an image</p>`,
		),
	},

	// Escapes and entities
	{
		name: "a backslash escapes punctuation",
		in: lines(
			"\\*not em\\* \\_not em\\_ \\`not code\\` \\[not a link\\](/x) \\# \\> \\- \\\\ \\~~no~~ \\<b\\>",
		),
		want: lines(
			"<p>*not em* _not em_ `not code` [not a link](/x) # &gt; - \\ ~~no~~ &lt;b&gt;</p>",
		),
	},
	{
		name: "a backslash before anything else is a backslash",
		in: lines(
			`\a \1 \  C:\path\file`,
		),
		want: lines(
			`<p>\a \1 \  C:\path\file</p>`,
		),
	},
	{
		name: "entities are decoded and escaped again",
		in: lines(
			`&amp; &lt; &gt; &quot; &#39; &#x27; &apos; &copy; &nbsp;| &#8212; &#x2014;`,
		),
		want: lines(
			"<p>&amp; &lt; &gt; &quot; &#39; &#39; &#39; © \u00a0| — —</p>",
		),
	},
	{
		name: "what is not an entity is text",
		in: lines(
			`&nope; &amp &#; &#x; &#xZZ; &#99999999; AT&T a & b`,
		),
		want: lines(
			`<p>&amp;nope; &amp;amp &amp;#; &amp;#x; &amp;#xZZ; &amp;#99999999; AT&amp;T a &amp; b</p>`,
		),
	},
	{
		name: "an entity is not markup",
		in: lines(
			`&#42;not em&#42; &#91;not a link](/x) &lt;b&gt;`,
		),
		want: lines(
			`<p>*not em* [not a link](/x) &lt;b&gt;</p>`,
		),
	},
	{
		name: "entities and escapes in destinations and titles",
		in: lines(
			`[a](/x?a=1&amp;b=2 "&quot;q&quot; \"e\"") [b](/x\_y)`,
		),
		want: lines(
			`<p><a href="/x?a=1&amp;b=2" title="&quot;q&quot; &quot;e&quot;">a</a> <a href="/x_y">b</a></p>`,
		),
	},
	{
		name: "nothing is decoded in code",
		in: lines(
			"`&amp; \\*` and",
			``,
			`    &amp; \*`,
		),
		want: lines(
			`<p><code>&amp;amp; \*</code> and</p>`,
			`<pre><code>&amp;amp; \*`,
			`</code></pre>`,
		),
	},
	{
		name: "a numeric entity for an invalid code point",
		in: lines(
			`&#0; &#xD800; &#x110000;`,
		),
		want: lines(
			"<p>\ufffd \ufffd \ufffd</p>",
		),
	},

	// Raw html
	{
		name: "inline tags come out as text",
		in: lines(
			`<b>bold</b> <i class="x">i</i> <br/> <span onclick="alert(1)">x</span>`,
		),
		want: lines(
			`<p>&lt;b&gt;bold&lt;/b&gt; &lt;i class=&quot;x&quot;&gt;i&lt;/i&gt; &lt;br/&gt; &lt;span onclick=&quot;alert(1)&quot;&gt;x&lt;/span&gt;</p>`,
		),
	},
	{
		name: "an html block comes out as text",
		in: lines(
			`<div class="note">`,
			`*emphasis still works*`,
			`</div>`,
		),
		want: lines(
			`<p>&lt;div class=&quot;note&quot;&gt;`,
			`<em>emphasis still works</em>`,
			`&lt;/div&gt;</p>`,
		),
	},
	{
		name: "comments and declarations come out as text",
		in: lines(
			`<!-- comment --> <?php x ?> <!DOCTYPE html>`,
		),
		want: lines(
			`<p>&lt;!-- comment --&gt; &lt;?php x ?&gt; &lt;!DOCTYPE html&gt;</p>`,
		),
	},
	{
		name: "the five special characters are escaped",
		in: lines(
			`a < b > c & d "e" 'f'`,
		),
		want: lines(
			`<p>a &lt; b &gt; c &amp; d &quot;e&quot; &#39;f&#39;</p>`,
		),
	},

	// Typed references
	{
		name: "a typed reference",
		in: lines(
			`See [[entity:lending.loan]].`,
		),
		want: lines(
			`<p>See <a class="ref" data-ref="entity:lending.loan" href="#/ref/entity:lending.loan">entity:lending.loan</a>.</p>`,
		),
	},
	{
		name: "a typed reference with a label",
		in: lines(
			`[[endpoint:GET /loans|the loans endpoint]] and [[decision:0007|ADR 7]]`,
		),
		want: lines(
			`<p><a class="ref" data-ref="endpoint:GET /loans" href="#/ref/endpoint:GET%20%2Floans">the loans endpoint</a> and <a class="ref" data-ref="decision:0007" href="#/ref/decision:0007">ADR 7</a></p>`,
		),
	},
	{
		name: "references in code are not recognised",
		in: lines(
			"`[[entity:a]]` and",
			``,
			"```",
			`[[entity:b]]`,
			"```",
			``,
			`    [[entity:c]]`,
		),
		want: lines(
			`<p><code>[[entity:a]]</code> and</p>`,
			`<pre><code>[[entity:b]]`,
			`</code></pre>`,
			`<pre><code>[[entity:c]]`,
			`</code></pre>`,
		),
	},
	{
		name: "spaces around target and label are trimmed",
		in: lines(
			`[[ entity:a | A label ]] [[entity:b|]] [[entity:c | ]]`,
		),
		want: lines(
			`<p><a class="ref" data-ref="entity:a" href="#/ref/entity:a">A label</a> <a class="ref" data-ref="entity:b" href="#/ref/entity:b">entity:b</a> <a class="ref" data-ref="entity:c" href="#/ref/entity:c">entity:c</a></p>`,
		),
	},
	{
		name: "not typed references",
		in: lines(
			`[[]] [[ ]] [[|label]] [[a]b]] [[a`,
			`b]] [ [a]] [[a] ]`,
		),
		want: lines(
			`<p>[[]] [[ ]] [[|label]] [[a]b]] [[a`,
			`b]] [ [a]] [[a] ]</p>`,
		),
	},
	{
		name: "the label is plain text",
		in: lines(
			"[[entity:a|*not em* `not code` <b>]]",
		),
		want: lines(
			"<p><a class=\"ref\" data-ref=\"entity:a\" href=\"#/ref/entity:a\">*not em* `not code` &lt;b&gt;</a></p>",
		),
	},
	{
		name: "special characters in a target",
		in: lines(
			`[[a&b<c>"d"'e']] [[a/b?c#d%e]] [[ø:å]]`,
		),
		want: lines(
			`<p><a class="ref" data-ref="a&amp;b&lt;c&gt;&quot;d&quot;&#39;e&#39;" href="#/ref/a&amp;b%3Cc%3E%22d%22%27e%27">a&amp;b&lt;c&gt;&quot;d&quot;&#39;e&#39;</a> <a class="ref" data-ref="a/b?c#d%e" href="#/ref/a%2Fb%3Fc%23d%25e">a/b?c#d%e</a> <a class="ref" data-ref="ø:å" href="#/ref/%C3%B8:%C3%A5">ø:å</a></p>`,
		),
	},
	{
		name: "references inside other markup",
		in: lines(
			`**[[a]]** *see [[b|bee]]* ~~[[c]]~~ and a list:`,
			``,
			`- [[d]]`,
			`- [ ] [[e]]`,
			``,
			`> [[f]]`,
		),
		want: lines(
			`<p><strong><a class="ref" data-ref="a" href="#/ref/a">a</a></strong> <em>see <a class="ref" data-ref="b" href="#/ref/b">bee</a></em> <del><a class="ref" data-ref="c" href="#/ref/c">c</a></del> and a list:</p>`,
			`<ul>`,
			`<li><a class="ref" data-ref="d" href="#/ref/d">d</a></li>`,
			`<li class="task"><input type="checkbox" disabled> <a class="ref" data-ref="e" href="#/ref/e">e</a></li>`,
			`</ul>`,
			`<blockquote>`,
			`<p><a class="ref" data-ref="f" href="#/ref/f">f</a></p>`,
			`</blockquote>`,
		),
	},
	{
		name: "references in a heading and a table",
		in: lines(
			`# About [[entity:loan|loans]]`,
			``,
			`| ref | note |`,
			`|-----|------|`,
			`| [[entity:a]] | [[entity:b\|B]] |`,
		),
		want: lines(
			`<h1 id="about-loans">About <a class="ref" data-ref="entity:loan" href="#/ref/entity:loan">loans</a></h1>`,
			`<table>`,
			`<thead>`,
			`<tr>`,
			`<th>ref</th>`,
			`<th>note</th>`,
			`</tr>`,
			`</thead>`,
			`<tbody>`,
			`<tr>`,
			`<td><a class="ref" data-ref="entity:a" href="#/ref/entity:a">entity:a</a></td>`,
			`<td><a class="ref" data-ref="entity:b" href="#/ref/entity:b">B</a></td>`,
			`</tr>`,
			`</tbody>`,
			`</table>`,
		),
	},
	{
		name: "a reference is a link: no link around it",
		in: lines(
			`[see [[entity:a]] here](/x)`,
		),
		want: lines(
			`<p>[see <a class="ref" data-ref="entity:a" href="#/ref/entity:a">entity:a</a> here](/x)</p>`,
		),
	},
	{
		name: "a reference in alt text is text",
		in: lines(
			`![the [[entity:a|A]] diagram](/a.png)`,
		),
		want: lines(
			`<p><img src="/a.png" alt="the A diagram" loading="lazy"></p>`,
		),
	},
	{
		name: "a reference before a destination",
		in: lines(
			`[[entity:a]](/x)`,
		),
		want: lines(
			`<p><a class="ref" data-ref="entity:a" href="#/ref/entity:a">entity:a</a>(/x)</p>`,
		),
	},
	{
		name: "an exclamation mark before a reference",
		in: lines(
			`![[entity:a]]`,
		),
		want: lines(
			`<p>!<a class="ref" data-ref="entity:a" href="#/ref/entity:a">entity:a</a></p>`,
		),
	},
	{
		name: "further pipes belong to the label",
		in: lines(
			`[[a|b|c]]`,
		),
		want: lines(
			`<p><a class="ref" data-ref="a" href="#/ref/a">b|c</a></p>`,
		),
	},
	{
		name: "an escaped bracket is no reference",
		in: lines(
			`\[[a]] and [\[a]]`,
		),
		want: lines(
			`<p>[[a]] and [[a]]</p>`,
		),
	},

	// White space
	{
		name: "tabs",
		in: lines(
			`- one`,
			``,
			"\ttwo",
			``,
			"\t\tcode",
		),
		want: lines(
			`<ul>`,
			`<li>`,
			`<p>one</p>`,
			`<p>two</p>`,
			`<pre><code>  code`,
			`</code></pre>`,
			`</li>`,
			`</ul>`,
		),
	},
	{
		name: "a tab after a list marker",
		in: lines(
			"-\titem",
			"1.\titem",
		),
		want: lines(
			`<ul>`,
			`<li>item</li>`,
			`</ul>`,
			`<ol>`,
			`<li>item</li>`,
			`</ol>`,
		),
	},
	{
		name: "nothing",
		in:   "",
		want: "",
	},
	{
		name: "only white space",
		in: lines(
			"   ",
			``,
			"\t",
		),
		want: "",
	},
}

// inputCases are documents that are awkward to write as lines of text.
var inputCases = []renderCase{
	{"CRLF line endings", "# a\r\n\r\none\r\ntwo  \r\nthree\r\n", "<h1 id=\"a\">a</h1>\n<p>one\ntwo<br>\nthree</p>\n"},
	{"CR line endings", "one\rtwo\r\r- a\r- b", "<p>one\ntwo</p>\n<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n"},
	{"no newline at the end", "# a", "<h1 id=\"a\">a</h1>\n"},
	{"no newline at the end of an open fence", "```\ncode", "<pre><code>code\n</code></pre>\n"},
	{"NUL becomes the replacement character", "a\x00b", "<p>a\ufffdb</p>\n"},
	{"invalid UTF-8 becomes the replacement character", "a\xffb \xc3", "<p>a\ufffdb \ufffd</p>\n"},
	{"the replacement character in a link is no scheme", "[x](java\x00script:alert(1))", "<p>x</p>\n"},
}

func TestRender(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range append(renderCases, inputCases...) {
		if seen[c.name] {
			t.Errorf("two cases are named %q", c.name)
		}
		seen[c.name] = true
		t.Run(c.name, func(t *testing.T) {
			got := Render(c.in)
			if got != c.want {
				t.Errorf("Render(%q)\n got: %q\nwant: %q", c.in, got, c.want)
			}
			if err := checkFragment(got); err != nil {
				t.Errorf("Render(%q) = %q: %v", c.in, got, err)
			}
		})
	}
}

// Quotes and list items nest to maxNesting. Deeper markers are text.
func TestRenderNestingIsBounded(t *testing.T) {
	for _, marker := range []string{"> ", "- ", "1. "} {
		out := Render(strings.Repeat(marker, 3*maxNesting) + "x")
		open := "<blockquote>"
		if marker != "> " {
			open = "<li>"
		}
		if got := strings.Count(out, open); got != maxNesting {
			t.Errorf("%q nested %d deep, want %d", marker, got, maxNesting)
		}
		if err := checkFragment(out); err != nil {
			t.Errorf("%q: %v", marker, err)
		}
	}
}

// Short rows are padded with empty cells, but not without end: a wide table
// with many short rows stops being a table.
func TestRenderTablePaddingIsBounded(t *testing.T) {
	const width, rows = 400, 400
	src := strings.Repeat("a|", width) + "\n" + strings.Repeat("-|", width) + "\n" + strings.Repeat("a\n", rows)
	out := Render(src)
	if got := strings.Count(out, "<td></td>"); got > maxAutoCells {
		t.Errorf("%d empty cells, want at most %d", got, maxAutoCells)
	}
	if !strings.Contains(out, "</table>\n<p>a\n") {
		t.Errorf("the rows past the bound should be a paragraph after the table")
	}
	if err := checkFragment(out); err != nil {
		t.Error(err)
	}
}
