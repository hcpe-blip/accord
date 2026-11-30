package markdown

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// The renderer is the only place that writes HTML. Every tag and attribute the
// package can emit is spelled out in this file, and every piece of text that
// comes from the source goes through escape on its way out.

type renderer struct {
	out strings.Builder
}

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

// escape writes text from the source, as text or as the value of an attribute.
func (r *renderer) escape(s string) {
	htmlEscaper.WriteString(&r.out, s)
}

func (r *renderer) raw(s string) { r.out.WriteString(s) }

// newline starts a new line unless the output is at the start of one.
func (r *renderer) newline() {
	if s := r.out.String(); len(s) > 0 && s[len(s)-1] != '\n' {
		r.out.WriteByte('\n')
	}
}

// block writes b. tight is set for the blocks of an item in a tight list, whose
// paragraphs are written without <p>.
func (r *renderer) block(b *block, tight bool) {
	switch b.kind {
	case kindDocument:
		for _, child := range b.children {
			r.block(child, false)
		}

	case kindParagraph:
		if !tight {
			r.newline()
			r.raw("<p>")
		}
		switch b.task {
		case taskOpen:
			r.raw(`<input type="checkbox" disabled> `)
		case taskDone:
			r.raw(`<input type="checkbox" disabled checked> `)
		}
		r.inlines(b.inlines)
		if !tight {
			r.raw("</p>\n")
		}

	case kindHeading:
		tag := "h" + strconv.Itoa(b.level)
		r.newline()
		r.raw("<" + tag + ` id="`)
		r.escape(b.id)
		r.raw(`">`)
		r.inlines(b.inlines)
		r.raw("</" + tag + ">\n")

	case kindCode:
		r.newline()
		r.raw("<pre><code")
		// The language is the first word of the info string. An entity may have
		// put any kind of white space there, and none of it may reach the class.
		if words := strings.Fields(b.info); len(words) > 0 {
			r.raw(` class="language-`)
			r.escape(words[0])
			r.raw(`"`)
		}
		r.raw(">")
		r.escape(b.text)
		r.raw("</code></pre>\n")

	case kindRule:
		r.newline()
		r.raw("<hr>\n")

	case kindQuote:
		r.newline()
		r.raw("<blockquote>\n")
		for _, child := range b.children {
			r.block(child, false)
		}
		r.newline()
		r.raw("</blockquote>\n")

	case kindList:
		tag := "ul"
		r.newline()
		if b.list.ordered {
			tag = "ol"
			r.raw("<ol")
			if b.list.start != 1 {
				r.raw(` start="` + strconv.Itoa(b.list.start) + `"`)
			}
			r.raw(">\n")
		} else {
			r.raw("<ul>\n")
		}
		for _, item := range b.children {
			if item.task != 0 {
				r.raw(`<li class="task">`)
			} else {
				r.raw("<li>")
			}
			for _, child := range item.children {
				r.block(child, b.list.tight)
			}
			r.raw("</li>\n")
		}
		r.raw("</" + tag + ">\n")

	case kindTable:
		r.newline()
		r.raw("<table>\n<thead>\n")
		r.row(b, b.rows[0], "th")
		r.raw("</thead>\n")
		if len(b.rows) > 1 {
			r.raw("<tbody>\n")
			for _, row := range b.rows[1:] {
				r.row(b, row, "td")
			}
			r.raw("</tbody>\n")
		}
		r.raw("</table>\n")
	}
}

func (r *renderer) row(table *block, cells []*inline, tag string) {
	r.raw("<tr>\n")
	for i, cell := range cells {
		r.raw("<" + tag)
		switch table.aligns[i] {
		case 'l':
			r.raw(` style="text-align:left"`)
		case 'c':
			r.raw(` style="text-align:center"`)
		case 'r':
			r.raw(` style="text-align:right"`)
		}
		r.raw(">")
		r.inlines(cell)
		r.raw("</" + tag + ">\n")
	}
	r.raw("</tr>\n")
}

func (r *renderer) inlines(root *inline) {
	for n := root.next; n != root; n = n.next {
		switch n.kind {
		case inText:
			r.escape(n.text)
		case inCode:
			r.raw("<code>")
			r.escape(n.text)
			r.raw("</code>")
		case inSoftBreak:
			r.raw("\n")
		case inHardBreak:
			r.raw("<br>\n")
		case inEmOpen:
			r.raw("<em>")
		case inEmClose:
			r.raw("</em>")
		case inStrongOpen:
			r.raw("<strong>")
		case inStrongClose:
			r.raw("</strong>")
		case inDelOpen:
			r.raw("<del>")
		case inDelClose:
			r.raw("</del>")
		case inLinkOpen:
			r.raw(`<a href="`)
			r.escape(n.dest)
			r.raw(`"`)
			r.title(n.title)
			if n.external {
				r.raw(` rel="noopener noreferrer"`)
			}
			r.raw(">")
		case inLinkClose:
			r.raw("</a>")
		case inImageOpen:
			alt, end := altText(n, root)
			if n.refused {
				r.escape(alt)
			} else {
				r.raw(`<img src="`)
				r.escape(n.dest)
				r.raw(`" alt="`)
				r.escape(alt)
				r.raw(`"`)
				r.title(n.title)
				r.raw(` loading="lazy">`)
			}
			n = end.prev
		case inRef:
			r.raw(`<a class="ref" data-ref="`)
			r.escape(n.dest)
			r.raw(`" href="#/ref/`)
			r.escape(url.PathEscape(n.dest))
			r.raw(`">`)
			r.escape(n.text)
			r.raw("</a>")
		}
	}
}

func (r *renderer) title(title string) {
	if title != "" {
		r.raw(` title="`)
		r.escape(title)
		r.raw(`"`)
	}
}

// cleanURL applies the URL policy to the destination of a link or an image.
// Allowed are http:, https: and mailto: URLs, and URLs without a scheme: relative
// ones and #fragments. Anything else is refused, and so is any URL with a control
// character in it, which is how a scheme is hidden from a check like this one.
//
// It returns the URL percent-encoded for use in an attribute, and whether it
// leads to another site.
func cleanURL(raw string) (href string, external, ok bool) {
	u := strings.TrimSpace(raw)
	for _, r := range u {
		if unicode.IsControl(r) {
			return "", false, false
		}
	}
	// What comes before the first colon is a scheme, unless a slash, a question
	// mark or a hash comes first: then the colon is part of a relative URL.
	if i := strings.IndexAny(u, ":/?#"); i >= 0 && u[i] == ':' {
		switch scheme := u[:i]; {
		case isScheme(scheme, "http"), isScheme(scheme, "https"):
			external = true
		case isScheme(scheme, "mailto"):
		default:
			return "", false, false
		}
	} else if strings.HasPrefix(u, "//") {
		external = true
	}
	return encodeURL(u), external, true
}

// encodeURL percent-encodes what does not belong in a URL as it is written,
// and leaves the percent-encoding that is already there alone.
func encodeURL(u string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case isLetter(c), isDigit(c), strings.IndexByte(";/?:@&=+$,-_.!~*'()#", c) >= 0:
			b.WriteByte(c)
		case c == '%' && i+2 < len(u) && digitValue(u[i+1]) < 16 && digitValue(u[i+2]) < 16:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}

// isScheme reports whether s is the scheme name, in any case.
func isScheme(s, name string) bool {
	return len(s) == len(name) && hasPrefixFold(s, name)
}
