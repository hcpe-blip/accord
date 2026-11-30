package markdown

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The checker reads the output of Render the way a browser would have to, and
// refuses anything that is not on the list below. It shares no code with the
// renderer: it is the second opinion on what Render may emit.

// allowedTags lists every tag Render may emit, with the attributes it may carry.
var allowedTags = map[string][]string{
	"h1": {"id"}, "h2": {"id"}, "h3": {"id"}, "h4": {"id"}, "h5": {"id"}, "h6": {"id"},
	"p":          nil,
	"br":         nil,
	"hr":         nil,
	"pre":        nil,
	"code":       {"class"},
	"blockquote": nil,
	"ul":         nil,
	"ol":         {"start"},
	"li":         {"class"},
	"input":      {"type", "disabled", "checked"},
	"table":      nil,
	"thead":      nil,
	"tbody":      nil,
	"tr":         nil,
	"th":         {"style"},
	"td":         {"style"},
	"em":         nil,
	"strong":     nil,
	"del":        nil,
	"a":          {"href", "title", "rel", "class", "data-ref"},
	"img":        {"src", "alt", "title", "loading"},
}

// voidTags have no closing tag.
var voidTags = map[string]bool{"br": true, "hr": true, "img": true, "input": true}

// entities are the only character references Render writes.
var entities = map[string]string{"&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": `"`, "&#39;": "'"}

var (
	tagNameRE   = regexp.MustCompile(`^[a-z][a-z0-9]*`)
	attrNameRE  = regexp.MustCompile(`^[a-z][a-z-]*`)
	schemeRE    = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)
	digitsRE    = regexp.MustCompile(`^[0-9]+$`)
	textAlignRE = regexp.MustCompile(`^text-align:(left|center|right)$`)
)

type attr struct {
	name     string
	value    string // with the entities resolved
	hasValue bool
}

// checkFragment reports the first thing in an HTML fragment that Render must
// never emit: a tag or attribute that is not on the list, an attribute value
// that is not allowed, a character that should have been escaped, or tags that
// do not nest.
func checkFragment(html string) error {
	var open []string
	for i := 0; i < len(html); {
		switch c := html[i]; c {
		case '<':
			end, name, closing, attrs, err := readTag(html, i)
			if err != nil {
				return fmt.Errorf("at offset %d: %w", i, err)
			}
			allowed, ok := allowedTags[name]
			if !ok {
				return fmt.Errorf("at offset %d: tag <%s> is not allowed", i, name)
			}
			switch {
			case closing:
				if voidTags[name] {
					return fmt.Errorf("at offset %d: closing tag for void <%s>", i, name)
				}
				if len(open) == 0 || open[len(open)-1] != name {
					return fmt.Errorf("at offset %d: </%s> does not close the open tag %v", i, name, open)
				}
				open = open[:len(open)-1]
			default:
				if err := checkAttrs(name, allowed, attrs); err != nil {
					return fmt.Errorf("at offset %d: <%s>: %w", i, name, err)
				}
				if name == "a" && slices.Contains(open, "a") {
					return fmt.Errorf("at offset %d: <a> inside <a>", i)
				}
				if !voidTags[name] {
					open = append(open, name)
				}
			}
			i = end
		case '>', '"', '\'':
			return fmt.Errorf("at offset %d: %q is not escaped in text", i, c)
		case '&':
			n, _, err := readEntity(html[i:])
			if err != nil {
				return fmt.Errorf("at offset %d: %w", i, err)
			}
			i += n
		default:
			i++
		}
	}
	if len(open) > 0 {
		return fmt.Errorf("tags left open: %v", open)
	}
	return nil
}

// readTag reads the tag that starts at html[i], in the one form Render writes:
// <name attr="value" attr> or </name>.
func readTag(html string, i int) (end int, name string, closing bool, attrs []attr, err error) {
	i++
	if i < len(html) && html[i] == '/' {
		closing = true
		i++
	}
	name = tagNameRE.FindString(html[i:])
	if name == "" {
		return 0, "", false, nil, fmt.Errorf("< does not start a tag")
	}
	i += len(name)
	for {
		if i >= len(html) {
			return 0, "", false, nil, fmt.Errorf("tag <%s> is not closed", name)
		}
		if html[i] == '>' {
			return i + 1, name, closing, attrs, nil
		}
		if closing || html[i] != ' ' {
			return 0, "", false, nil, fmt.Errorf("unexpected %q in tag <%s>", html[i], name)
		}
		i++
		a := attr{name: attrNameRE.FindString(html[i:])}
		if a.name == "" {
			return 0, "", false, nil, fmt.Errorf("malformed attribute in tag <%s>", name)
		}
		i += len(a.name)
		if i < len(html) && html[i] == '=' {
			if i+1 >= len(html) || html[i+1] != '"' {
				return 0, "", false, nil, fmt.Errorf("value of %s is not in double quotes", a.name)
			}
			i += 2
			var value strings.Builder
			for {
				if i >= len(html) {
					return 0, "", false, nil, fmt.Errorf("value of %s is not closed", a.name)
				}
				c := html[i]
				if c == '"' {
					i++
					break
				}
				switch c {
				case '<', '>', '\'':
					return 0, "", false, nil, fmt.Errorf("%q is not escaped in the value of %s", c, a.name)
				case '&':
					n, decoded, err := readEntity(html[i:])
					if err != nil {
						return 0, "", false, nil, fmt.Errorf("in the value of %s: %w", a.name, err)
					}
					value.WriteString(decoded)
					i += n
				default:
					value.WriteByte(c)
					i++
				}
			}
			a.value, a.hasValue = value.String(), true
		}
		attrs = append(attrs, a)
	}
}

func readEntity(s string) (n int, decoded string, err error) {
	for entity, char := range entities {
		if strings.HasPrefix(s, entity) {
			return len(entity), char, nil
		}
	}
	return 0, "", fmt.Errorf("& is not escaped: %.12q", s)
}

func checkAttrs(tag string, allowed []string, attrs []attr) error {
	seen := map[string]string{}
	for _, a := range attrs {
		if strings.HasPrefix(a.name, "on") {
			return fmt.Errorf("event handler attribute %s", a.name)
		}
		if !slices.Contains(allowed, a.name) {
			return fmt.Errorf("attribute %s is not allowed", a.name)
		}
		if _, dup := seen[a.name]; dup {
			return fmt.Errorf("attribute %s twice", a.name)
		}
		seen[a.name] = a.value

		var ok bool
		switch a.name {
		case "disabled", "checked":
			ok = !a.hasValue
		case "href", "src":
			if err := checkURL(a.value); err != nil {
				return fmt.Errorf("%s=%q: %w", a.name, a.value, err)
			}
			ok = a.hasValue
		case "class":
			switch tag {
			case "code":
				ok = strings.HasPrefix(a.value, "language-") && len(a.value) > len("language-") && !strings.ContainsAny(a.value, " \t\n")
			case "li":
				ok = a.value == "task"
			case "a":
				ok = a.value == "ref"
			}
		case "type":
			ok = a.value == "checkbox"
		case "loading":
			ok = a.value == "lazy"
		case "rel":
			ok = a.value == "noopener noreferrer"
		case "style":
			ok = textAlignRE.MatchString(a.value)
		case "start":
			ok = digitsRE.MatchString(a.value)
		case "id":
			ok = a.value != "" && !strings.ContainsAny(a.value, " \t\n")
		default: // title, alt, data-ref: any text
			ok = a.hasValue
		}
		if !ok {
			return fmt.Errorf("%s=%q is not allowed", a.name, a.value)
		}
	}

	// What must be there.
	need := map[string][]string{"a": {"href"}, "img": {"src", "alt", "loading"}, "input": {"type", "disabled"}}
	for _, name := range need[tag] {
		if _, ok := seen[name]; !ok {
			return fmt.Errorf("attribute %s is missing", name)
		}
	}
	if tag == "a" {
		_, isRef := seen["class"]
		_, hasTarget := seen["data-ref"]
		if isRef != hasTarget || isRef != strings.HasPrefix(seen["href"], "#/ref/") {
			return fmt.Errorf("class, data-ref and a #/ref/ href belong together")
		}
		if _, hasRel := seen["rel"]; hasRel != isExternal(seen["href"]) {
			return fmt.Errorf("rel must be on links to http(s) and only there, href=%q", seen["href"])
		}
	}
	return nil
}

// checkURL refuses a URL that a browser could read as anything but http, https,
// mailto or a relative reference. Browsers drop tabs and newlines from a URL and
// white space and control characters from its start before they look for the
// scheme, so those must not be there at all.
func checkURL(u string) error {
	for _, r := range u {
		if r < 0x20 || r == 0x7F {
			return fmt.Errorf("control character %q", r)
		}
	}
	lower := strings.ToLower(u)
	if lower != strings.TrimSpace(lower) || strings.Contains(lower, " ") {
		return fmt.Errorf("white space")
	}
	if scheme := schemeRE.FindString(lower); scheme != "" && scheme != "http:" && scheme != "https:" && scheme != "mailto:" {
		return fmt.Errorf("scheme %s", scheme)
	}
	return nil
}

func isExternal(href string) bool {
	lower := strings.ToLower(href)
	return strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:") || strings.HasPrefix(lower, "//")
}

// The checker is only worth something if it refuses what it should.
func TestCheckerRefuses(t *testing.T) {
	bad := []string{
		`<script>alert(1)</script>`,
		`<p onclick="x">a</p>`,
		`<a href="/x" onclick="x">a</a>`,
		`<a href="javascript:alert(1)">a</a>`,
		`<a href="JaVaScRiPt:alert(1)">a</a>`,
		`<a href=" javascript:alert(1)">a</a>`,
		`<a href="java&#9;script:alert(1)">a</a>`,
		`<a href="data:text/html,x">a</a>`,
		`<a href="vbscript:x">a</a>`,
		`<img src="javascript:alert(1)" alt="" loading="lazy">`,
		`<img src="x" alt="" loading="lazy" onerror="x">`,
		`<img src="x" alt="">`,
		`<a href=/x>a</a>`,
		`<a href='/x'>a</a>`,
		`<a href="/x" target="_blank">a</a>`,
		`<a href="/x" style="color:red">a</a>`,
		`<a href="https://example.com">a</a>`,
		`<a href="/x" rel="noopener noreferrer">a</a>`,
		`<a class="ref" href="/x">a</a>`,
		`<a href="/x"><a href="/y">a</a></a>`,
		`<p style="text-align:left">a</p>`,
		`<td style="background:url(x)">a</td>`,
		`<li class="x">a</li>`,
		`<code class="x">a</code>`,
		`<input type="text" disabled>`,
		`<input type="checkbox">`,
		`<h1 id="">a</h1>`,
		`<p>a`,
		`<p>a</em></p>`,
		`<em><strong>a</em></strong>`,
		`<br></br>`,
		`<p>a < b</p>`,
		`<p>a > b</p>`,
		`<p>a & b</p>`,
		`<p>a &copy; b</p>`,
		`<p>"a"</p>`,
		`<p>'a'</p>`,
		`<a href="/x" title="a<b">a</a>`,
		`<a href="/x" title="a'b">a</a>`,
		`<iframe></iframe>`,
		`<div></div>`,
		`<P>a</P>`,
		`<p >a</p>`,
		`<!-- x -->`,
	}
	for _, html := range bad {
		if err := checkFragment(html); err == nil {
			t.Errorf("checkFragment(%q) = nil, want an error", html)
		}
	}
	good := []string{
		``,
		`<p>a &amp; b &lt; c &gt; d &quot;e&quot; &#39;f&#39;</p>`,
		`<a href="https://example.com/?a=1&amp;b=2" title="t" rel="noopener noreferrer">a</a>`,
		`<a href="mailto:a@b.example">a</a><a href="#x">b</a><a href="x/y:z">c</a><a href="?q=a:b">d</a>`,
		`<a class="ref" data-ref="entity:x" href="#/ref/entity:x">x</a>`,
		`<img src="a.png" alt="" title="t" loading="lazy">`,
		`<ul>` + "\n" + `<li class="task"><input type="checkbox" disabled checked> a</li>` + "\n" + `</ul>`,
		`<pre><code class="language-go">x</code></pre><ol start="3"><li>a</li></ol>`,
		`<table><thead><tr><th style="text-align:center">a</th></tr></thead></table>`,
	}
	for _, html := range good {
		if err := checkFragment(html); err != nil {
			t.Errorf("checkFragment(%q) = %v, want nil", html, err)
		}
	}
}
