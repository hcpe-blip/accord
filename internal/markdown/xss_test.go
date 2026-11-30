package markdown

import (
	"regexp"
	"strings"
	"testing"
)

// xssInputs are documents written to get script into the page: raw HTML, URLs
// that hide a scheme, and text that tries to close the attribute it is put in.
var xssInputs = []string{
	// Raw HTML, as blocks and inline.
	`<script>alert(1)</script>`,
	"<script>\nalert(1)\n</script>\n",
	`<SCRIPT SRC=//evil.example/x.js></SCRIPT>`,
	`<scr<script>ipt>alert(1)</scr</script>ipt>`,
	`</p><script>alert(1)</script><p>`,
	`<img src=x onerror=alert(1)>`,
	`<img src="x" onerror="alert(1)">`,
	`<svg/onload=alert(1)>`,
	`<svg><script>alert(1)</script></svg>`,
	`<body onload=alert(1)>`,
	`<iframe src="javascript:alert(1)"></iframe>`,
	`<a href="javascript:alert(1)">x</a>`,
	`<a href=javascript:alert(1)>x</a>`,
	`<div style="background:url(javascript:alert(1))">x</div>`,
	`<details open ontoggle=alert(1)>`,
	`<input autofocus onfocus=alert(1)>`,
	`<math><mtext><script>alert(1)</script></mtext></math>`,
	`<!--<script>alert(1)</script>-->`,
	`<![CDATA[<script>alert(1)</script>]]>`,
	`<?xml version="1.0"?><script>alert(1)</script>`,
	`<object data="javascript:alert(1)"></object>`,
	`<form action="javascript:alert(1)"><button>x</button></form>`,
	`<base href="javascript:alert(1)//">`,
	`<style>@import "javascript:alert(1)";</style>`,
	`<meta http-equiv="refresh" content="0;url=javascript:alert(1)">`,

	// The same inside every kind of block and inline.
	"# <script>alert(1)</script>",
	"<script>alert(1)</script>\n===",
	"- <script>alert(1)</script>\n- <img src=x onerror=alert(1)>",
	"1. <script>alert(1)</script>",
	"- [x] <script>alert(1)</script>",
	"> <script>alert(1)</script>",
	"| <script>alert(1)</script> | a |\n|---|---|\n| <img src=x onerror=alert(1)> | b |",
	"```\n<script>alert(1)</script>\n```",
	"    <script>alert(1)</script>",
	"`<script>alert(1)</script>`",
	"*<script>alert(1)</script>* **<img src=x onerror=alert(1)>** ~~<svg onload=alert(1)>~~",
	"[<script>alert(1)</script>](/u)",
	"[<img src=x onerror=alert(1)>](/u)",
	`\<script\>alert(1)\</script\>`,

	// Entities that stand for markup.
	`&lt;script&gt;alert(1)&lt;/script&gt;`,
	`&#60;script&#62;alert(1)&#60;/script&#62;`,
	`&#x3C;img src=x onerror=alert(1)&#x3E;`,
	`&amp;lt;script&amp;gt;alert(1)&amp;lt;/script&amp;gt;`,
	`&LT;script&GT;alert(1)`,
	`&#x3c;script&#x3e; &#0060;script&#0062; &#x003c;script&#x003e;`,

	// javascript: in a link.
	`[x](javascript:alert(1))`,
	`[x](JAVASCRIPT:alert(1))`,
	`[x](JaVaScRiPt:alert(1))`,
	`[x]( javascript:alert(1))`,
	`[x](<javascript:alert(1)>)`,
	`[x](<  javascript:alert(1)>)`,
	`[x](<java script:alert(1)>)`,
	"[x](<java\tscript:alert(1)>)",
	"[x](<\tjavascript:alert(1)>)",
	"[x](<java\rscript:alert(1)>)",
	"[x](<\x01javascript:alert(1)>)",
	"[x](<java\x00script:alert(1)>)",
	"[x](<\x1fjavascript:alert(1)>)",
	"[x](\u00A0javascript:alert(1))",
	"[x](\u200Bjavascript:alert(1))",
	"[x](\uFEFFjavascript:alert(1))",
	"[x](\u2028javascript:alert(1))",
	"[x](\u3000javascript:alert(1))",
	`[x](javascript:alert(1) "title")`,
	`[x](<javascript:alert(1)> 'title')`,
	`[x](javascript://example.com/%0Aalert(1))`,
	`[x](javascript:/*--></title></style></textarea></script><svg/onload=alert(1)>*/)`,

	// javascript: behind entities and escapes.
	`[x](&#106;avascript:alert(1))`,
	`[x](&#x6A;avascript:alert(1))`,
	`[x](&#X6a;avascript:alert(1))`,
	`[x](java&#115;cript:alert(1))`,
	`[x](javascript&colon;alert(1))`,
	`[x](javascript&#58;alert(1))`,
	`[x](javascript&#x3A;alert(1))`,
	`[x](javascript&#X3a;alert(1))`,
	`[x](JaVaScRiPt&colon;alert&lpar;1&rpar;)`,
	`[x](java&Tab;script:alert(1))`,
	`[x](java&NewLine;script:alert(1))`,
	`[x](java&#9;script:alert(1))`,
	`[x](java&#10;script:alert(1))`,
	`[x](java&#13;script:alert(1))`,
	`[x](&#1;javascript:alert(1))`,
	`[x](&#14;javascript:alert(1))`,
	`[x](&Tab;javascript:alert(1))`,
	`[x](&NewLine;javascript:alert(1))`,
	`[x](&nbsp;javascript:alert(1))`,
	`[x](&#0;javascript:alert(1))`,
	`[x](&#32;javascript:alert(1))`,
	`[x](&#x20;javascript:alert(1))`,
	`[x](javascript\:alert(1))`,
	`[x](\javascript:alert(1))`,
	`[x](j\avascript:alert(1))`,

	// Entities that are malformed on purpose, and double encoding.
	`[x](&#106avascript:alert(1))`,
	`[x](&#x6Aavascript:alert(1))`,
	`[x](&#00000106;avascript:alert(1))`,
	`[x](javascript&#0000058;alert(1))`,
	`[x](jav&#x0A;ascript:alert(1))`,
	`[x](jav&#x09ascript:alert(1))`,
	`[x](&amp;#106;avascript:alert(1))`,
	`[x](javascript&amp;colon;alert(1))`,
	`[x](javascript%3Aalert(1))`,
	`[x](%6Aavascript:alert(1))`,
	`[x](java%0Ascript:alert(1))`,
	`[x](&#xD800;javascript:alert(1))`,
	`[x](&#x110000;javascript:alert(1))`,

	// Other schemes.
	`[x](data:text/html,<script>alert(1)</script>)`,
	`[x](data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==)`,
	`[x](DATA:text/html,x)`,
	`[x](vbscript:msgbox(1))`,
	`[x](VBScript:msgbox(1))`,
	`[x](file:///etc/passwd)`,
	`[x](blob:https://example.com/1)`,
	`[x](view-source:javascript:alert(1))`,
	`[x](feed:javascript:alert(1))`,
	`[x](jar:javascript:alert(1))`,
	`[x](livescript:alert(1))`,
	`[x](mocha:alert(1))`,
	`[x](ws://example.com)`,
	`[x](tel:+4512345678)`,
	`[x](x-javascript:alert(1))`,
	`[x](javascript+x:alert(1))`,

	// Reference definitions and autolinks.
	"[x]\n\n[x]: javascript:alert(1)",
	"[x][y]\n\n[y]: <javascript:alert(1)> \"t\"",
	"[x][]\n\n[x]: &#106;avascript:alert(1)",
	"![x][y]\n\n[y]: javascript:alert(1)",
	`<javascript:alert(1)>`,
	`<JAVASCRIPT:alert(1)>`,
	`<vbscript:msgbox(1)>`,
	`<data:text/html,x>`,
	`<javascript:alert(1)@example.com>`,
	`<a@b.example"onmouseover="alert(1)>`,

	// Images.
	`![x](javascript:alert(1))`,
	`![x](JaVaScRiPt:alert(1))`,
	`![x](&#106;avascript:alert(1))`,
	`![x](data:image/svg+xml;base64,PHN2ZyBvbmxvYWQ9YWxlcnQoMSk+)`,
	`![x](vbscript:msgbox(1))`,
	`[![x](javascript:alert(1))](javascript:alert(2))`,
	`![![x](javascript:alert(1))](javascript:alert(2))`,

	// Breaking out of an attribute: titles, alt text, URLs.
	`[x](/u "t\" onmouseover=\"alert(1)")`,
	`[x](/u 't" onmouseover="alert(1)')`,
	`[x](/u (t" onmouseover="alert(1)))`,
	`[x](/u "'><script>alert(1)</script>")`,
	`[x](/u "&quot; onmouseover=&quot;alert(1)")`,
	`[x](/u "&#34; onmouseover=&#34;alert(1)")`,
	`![x](/i.png "t\" onerror=\"alert(1)")`,
	`![x](/i.png 't" onload="alert(1)')`,
	`![x" onerror="alert(1)](/i.png)`,
	`![x' onerror='alert(1)](/i.png)`,
	`!["><script>alert(1)</script>](/i.png)`,
	"![`\" onerror=\"alert(1)`](/i.png)",
	`![&quot; onerror=&quot;alert(1)](/i.png)`,
	`[x](/u"onmouseover="alert(1))`,
	`[x](/u'onmouseover='alert(1))`,
	`[x](<" onmouseover="alert(1)>)`,
	`[x](</u"><script>alert(1)</script>>)`,
	`[x](/u&quot;onmouseover=&quot;alert(1))`,
	`![x](/i.png"onerror="alert(1))`,
	`[x](mailto:a@b.example"onmouseover="alert(1))`,
	`https://example.com/"onmouseover="alert(1)`,
	`https://example.com/'onmouseover='alert(1)`,
	`http://example.com/<script>alert(1)</script>`,
	`<https://example.com/"onmouseover="alert(1)>`,

	// Breaking out of an attribute: typed references, info strings, headings.
	`[[x" onmouseover="alert(1)]]`,
	`[[x' onmouseover='alert(1)]]`,
	`[[x"><script>alert(1)</script>]]`,
	`[[x|<img src=x onerror=alert(1)>]]`,
	`[[x|" onmouseover="alert(1)]]`,
	`[["><svg onload=alert(1)>|label]]`,
	`[[x&quot; onmouseover=&quot;alert(1)]]`,
	`[[</a><script>alert(1)</script>]]`,
	"```\"><script>alert(1)</script>\ncode\n```",
	"``` x\" onmouseover=\"alert(1)\ncode\n```",
	"~~~ js' onload='alert(1)\n~~~",
	"~~~&quot;><script>alert(1)</script>\n~~~",
	"```a&#10;second-class\ncode\n```",
	"```a&#12;second-class&#13;third\ncode\n```",
	"~~~ a&Tab;second-class&#32;third\n~~~",
	`# "><script>alert(1)</script>`,
	`# x" onmouseover="alert(1)`,
	"x\" onmouseover=\"alert(1)\n===",
	"| a |\n|:-\" onmouseover=\"alert(1)|\n| b |",
	`1" onmouseover="alert(1). x`,
}

var scriptTagRE = regexp.MustCompile(`(?i)<\s*/?\s*script`)

func TestXSS(t *testing.T) {
	if len(xssInputs) < 25 {
		t.Fatalf("only %d hostile inputs", len(xssInputs))
	}
	for _, src := range xssInputs {
		out := Render(src)
		if scriptTagRE.MatchString(out) {
			t.Errorf("Render(%q) = %q: holds a script tag", src, out)
		}
		// The checker refuses every tag and attribute that is not on the list,
		// event handlers among them, and every URL with a scheme that is not.
		if err := checkFragment(out); err != nil {
			t.Errorf("Render(%q) = %q: %v", src, out, err)
			continue
		}
		for _, tag := range tagsOf(t, out) {
			for _, a := range tag.attrs {
				if strings.HasPrefix(a.name, "on") {
					t.Errorf("Render(%q) = %q: event handler %s", src, out, a.name)
				}
				// A #fragment cannot run script whatever it holds, and a typed
				// reference may put its target there. Everywhere else the word
				// must not appear at all.
				if (a.name == "href" || a.name == "src") && !strings.HasPrefix(a.value, "#") &&
					strings.Contains(strings.ToLower(a.value), "javascript:") {
					t.Errorf("Render(%q) = %q: javascript: in %s", src, out, a.name)
				}
			}
		}
		// The other three read the same tree. They must cope as well.
		Headings(src)
		Refs(src)
		PlainText(src)
	}
}

type tag struct {
	name  string
	attrs []attr
}

// tagsOf lists the opening tags of a fragment that passed checkFragment.
func tagsOf(t *testing.T, html string) []tag {
	t.Helper()
	var tags []tag
	for i := 0; i < len(html); {
		if html[i] != '<' {
			i++
			continue
		}
		end, name, closing, attrs, err := readTag(html, i)
		if err != nil {
			t.Fatalf("%q: %v", html, err)
		}
		if !closing {
			tags = append(tags, tag{name, attrs})
		}
		i = end
	}
	return tags
}

// What a hostile link, image or reference comes out as, exactly.
func TestXSSOutput(t *testing.T) {
	cases := []struct{ in, want string }{
		// A link that is not allowed is its text, an image its alt text.
		{`[click *me*](javascript:alert(1))`, "<p>click <em>me</em></p>\n"},
		{`[x](JaVaScRiPt:alert(1))`, "<p>x</p>\n"},
		{`[x](<  javascript:alert(1)>)`, "<p>x</p>\n"},
		{`[x](&#106;avascript:alert(1))`, "<p>x</p>\n"},
		{`[x](javascript&colon;alert(1))`, "<p>x</p>\n"},
		{`[x](java&Tab;script:alert(1))`, "<p>x</p>\n"},
		{"[x](\u200Bjavascript:alert(1))", "<p>x</p>\n"},
		{`[x](data:text/html;base64,PHNjcmlwdD4=)`, "<p>x</p>\n"},
		{`[x](vbscript:msgbox(1))`, "<p>x</p>\n"},
		{`![an *image*](javascript:alert(1))`, "<p>an image</p>\n"},
		{`![x](data:image/png;base64,AAAA)`, "<p>x</p>\n"},
		{"[x]\n\n[x]: javascript:alert(1)\n", "<p>x</p>\n"},
		{`[![a](vbscript:x)](/ok)`, "<p><a href=\"/ok\">a</a></p>\n"},

		// An autolink that is not allowed stays as written.
		{`<javascript:alert(1)>`, "<p>&lt;javascript:alert(1)&gt;</p>\n"},

		// What is not a scheme to a browser is a relative URL, and is encoded.
		{`[x](javascript%3Aalert(1))`, "<p><a href=\"javascript%3Aalert(1)\">x</a></p>\n"},
		{`[x](&#106avascript:alert(1))`, "<p><a href=\"&amp;#106avascript:alert(1)\">x</a></p>\n"},

		// Quotes cannot end an attribute.
		{`[x](/u "t\" onmouseover=\"alert(1)")`, "<p><a href=\"/u\" title=\"t&quot; onmouseover=&quot;alert(1)\">x</a></p>\n"},
		{`![a" onerror="alert(1)](/i.png 't')`, "<p><img src=\"/i.png\" alt=\"a&quot; onerror=&quot;alert(1)\" title=\"t\" loading=\"lazy\"></p>\n"},
		{`[x](/u"onmouseover="alert(1))`, "<p><a href=\"/u%22onmouseover=%22alert(1)\">x</a></p>\n"},
		{`[x](/u'onmouseover='alert(1))`, "<p><a href=\"/u&#39;onmouseover=&#39;alert(1)\">x</a></p>\n"},
		{`[[x" onmouseover="alert(1)|<b>]]`, "<p><a class=\"ref\" data-ref=\"x&quot; onmouseover=&quot;alert(1)\" href=\"#/ref/x%22%20onmouseover=%22alert%281%29\">&lt;b&gt;</a></p>\n"},
		{"``` \"><script>\nx\n```\n", "<pre><code class=\"language-&quot;&gt;&lt;script&gt;\">x\n</code></pre>\n"},

		// White space from an entity cannot add a second class.
		{"```a&#10;second-class\nx\n```\n", "<pre><code class=\"language-a\">x\n</code></pre>\n"},
		{"~~~ a&Tab;second&#32;third&#12;fourth\n~~~\n", "<pre><code class=\"language-a\"></code></pre>\n"},
		{`# "><script>alert(1)</script>`, "<h1 id=\"script-alert-1-script\">&quot;&gt;&lt;script&gt;alert(1)&lt;/script&gt;</h1>\n"},

		// A typed reference is a fragment whatever its target says.
		{`[[javascript:alert(1)]]`, "<p><a class=\"ref\" data-ref=\"javascript:alert(1)\" href=\"#/ref/javascript:alert%281%29\">javascript:alert(1)</a></p>\n"},

		// Raw HTML is text.
		{`<img src=x onerror=alert(1)>`, "<p>&lt;img src=x onerror=alert(1)&gt;</p>\n"},
		{"<script>\nalert(1)\n</script>\n", "<p>&lt;script&gt;\nalert(1)\n&lt;/script&gt;</p>\n"},
		{`&lt;script&gt; &#60;script&#62;`, "<p>&lt;script&gt; &lt;script&gt;</p>\n"},
	}
	for _, c := range cases {
		if got := Render(c.in); got != c.want {
			t.Errorf("Render(%q)\n got: %q\nwant: %q", c.in, got, c.want)
		}
	}
}

// The URL policy, one URL at a time.
func TestCleanURL(t *testing.T) {
	cases := []struct {
		raw      string
		href     string
		external bool
		ok       bool
	}{
		{"https://example.com/a?b=c#d", "https://example.com/a?b=c#d", true, true},
		{"HTTP://EXAMPLE.COM", "HTTP://EXAMPLE.COM", true, true},
		{"mailto:a@b.example", "mailto:a@b.example", false, true},
		{"MailTo:a@b.example", "MailTo:a@b.example", false, true},
		{"//example.com/x", "//example.com/x", true, true},
		{"", "", false, true},
		{"page.md", "page.md", false, true},
		{"/abs/page.md", "/abs/page.md", false, true},
		{"../up.md#part", "../up.md#part", false, true},
		{"#part", "#part", false, true},
		{"?q=a:b", "?q=a:b", false, true},
		{"./a:b", "./a:b", false, true},
		{"a/b:c", "a/b:c", false, true},
		{"  /padded  ", "/padded", false, true},
		{"/a b", "/a%20b", false, true},
		{"/ä", "/%C3%A4", false, true},
		{"/a%20b%2", "/a%20b%252", false, true},
		{`/a"b<c>d\e`, "/a%22b%3Cc%3Ed%5Ce", false, true},

		{"javascript:alert(1)", "", false, false},
		{"JAVASCRIPT:alert(1)", "", false, false},
		{" javascript:alert(1)", "", false, false},
		{"\tjavascript:alert(1)", "", false, false},
		{"java\tscript:alert(1)", "", false, false},
		{"java\nscript:alert(1)", "", false, false},
		{"java\x00script:alert(1)", "", false, false},
		{"\u00A0javascript:alert(1)", "", false, false},
		{"\u200Bjavascript:alert(1)", "", false, false},
		{"\u0085javascript:alert(1)", "", false, false},
		{"data:text/html,x", "", false, false},
		{"vbscript:x", "", false, false},
		{"file:///etc/passwd", "", false, false},
		{"ftp://example.com", "", false, false},
		{"tel:+45", "", false, false},
		{"x:y", "", false, false},
		{":y", "", false, false},
		{"http\x01://example.com", "", false, false},
		{"/path\x7f", "", false, false},
		{"httpſ://example.com", "", false, false},
	}
	for _, c := range cases {
		href, external, ok := cleanURL(c.raw)
		if href != c.href || external != c.external || ok != c.ok {
			t.Errorf("cleanURL(%q) = %q, %v, %v, want %q, %v, %v", c.raw, href, external, ok, c.href, c.external, c.ok)
		}
	}
}
