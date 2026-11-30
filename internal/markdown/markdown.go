// Package markdown renders Markdown to an HTML fragment that is safe to assign
// to innerHTML.
//
// The dialect is CommonMark for headings, paragraphs, code blocks, block quotes,
// lists, thematic breaks, code spans, emphasis, links, images, autolinks, escapes
// and entities, with GitHub's tables, strikethrough, task lists and bare URL
// links, and one extension of our own: typed references, written [[target]] or
// [[target|label]].
//
// Raw HTML is never passed through: it comes out as visible text. Link and image
// URLs may only be http:, https:, mailto:, relative or a #fragment. The only tags
// and attributes Render emits are the ones the renderer in render.go writes.
//
// Where it differs from CommonMark and GitHub on purpose:
//
//   - Raw HTML is text, as a block and inline.
//   - A link whose URL is not allowed is its text, an image its alt text, and an
//     autolink in angle brackets stays as written. A URL with a colon before its
//     first slash, such as "10:30.md", counts as having a scheme.
//   - An asterisk between a digit and a letter or digit is no emphasis, so that
//     2*3*4 stays as written.
//   - A link takes over the autolinks and bare URLs in its text, where
//     CommonMark puts a link in a link. A typed reference is a link itself:
//     brackets around it do not make one.
//   - Bare URLs are linked when they start with http:// or https://. Not www.
//     and not email addresses.
//   - Block quotes and list items nest to maxNesting, and tables pad short rows
//     up to maxAutoCells, to keep the work bounded on hostile input.
package markdown

import (
	"strconv"
	"strings"
	"unicode"
)

// Heading is one heading of a document.
type Heading struct {
	Level int    // 1 to 6
	Text  string // plain text of the heading, inline markup stripped
	ID    string // the id attribute Render gives this heading
}

// Render converts Markdown to an HTML fragment. Raw HTML in the source is escaped,
// never passed through. The result is safe to assign to innerHTML.
func Render(src string) string {
	var r renderer
	r.block(parse(src), false)
	return r.out.String()
}

// Headings lists the headings of a document in order, with the same IDs Render emits.
// The result is empty, not nil, when the document has no headings.
func Headings(src string) []Heading {
	headings := []Heading{}
	walk(parse(src), func(b *block) {
		if b.kind == kindHeading {
			headings = append(headings, Heading{Level: b.level, Text: b.plain, ID: b.id})
		}
	})
	return headings
}

// Refs lists the targets of every [[target]] reference in the document, in order,
// duplicates included. References inside code spans and code blocks do not count.
// Neither does one inside the alt text of an image, which Render shows as text.
// The result is empty, not nil, when the document has no references.
func Refs(src string) []string {
	refs := []string{}
	collect := func(root *inline) {
		for n := root.next; n != root; n = n.next {
			switch n.kind {
			case inRef:
				refs = append(refs, n.dest)
			case inImageOpen:
				_, end := altText(n, root)
				n = end.prev
			}
		}
	}
	walk(parse(src), func(b *block) {
		if b.inlines != nil {
			collect(b.inlines)
		}
		for _, row := range b.rows {
			for _, cell := range row {
				collect(cell)
			}
		}
	})
	return refs
}

// PlainText returns the document's text with all markup removed, blocks separated
// by single newlines. Used for search indexes and short previews.
//
// The text is not HTML: escape it before putting it in a page. A paragraph is one
// line, a table one line per row, a code block one line per line of code. Every
// line is trimmed and none is empty.
func PlainText(src string) string {
	var out strings.Builder
	line := func(s string) {
		s = oneLine(s)
		if s == "" {
			return
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(s)
	}
	walk(parse(src), func(b *block) {
		switch b.kind {
		case kindParagraph, kindHeading:
			line(plainText(b.inlines))
		case kindCode:
			for l := range strings.SplitSeq(b.text, "\n") {
				line(l)
			}
		case kindTable:
			for _, row := range b.rows {
				var cells []string
				for _, cell := range row {
					if s := oneLine(plainText(cell)); s != "" {
						cells = append(cells, s)
					}
				}
				line(strings.Join(cells, " "))
			}
		}
	})
	return out.String()
}

// parse builds the block tree of a document, with the inline content of every
// leaf parsed and every heading given its id.
func parse(src string) *block {
	src = strings.ToValidUTF8(src, "\uFFFD")
	src = strings.ReplaceAll(src, "\x00", "\uFFFD")
	if strings.IndexByte(src, '\r') >= 0 {
		src = strings.ReplaceAll(src, "\r\n", "\n")
		src = strings.ReplaceAll(src, "\r", "\n")
	}
	root, refs := parseBlocks(src)
	ids := idSet{used: map[string]bool{}, next: map[string]int{}}
	walk(root, func(b *block) {
		switch b.kind {
		case kindItem:
			// GitHub task list item: the first paragraph opens with [ ] or [x].
			if len(b.children) > 0 && b.children[0].kind == kindParagraph {
				first := b.children[0]
				if state, rest, ok := cutTaskMarker(first.text); ok {
					b.task, first.task, first.text = state, state, rest
				}
			}
		case kindParagraph:
			b.inlines = parseInlines(b.text, refs)
		case kindHeading:
			b.inlines = parseInlines(b.text, refs)
			b.plain = oneLine(plainText(b.inlines))
			b.id = ids.unique(slug(b.plain))
		case kindTable:
			b.rows = make([][]*inline, len(b.cells))
			for i, row := range b.cells {
				b.rows[i] = make([]*inline, len(row))
				for j, cell := range row {
					b.rows[i][j] = parseInlines(cell, refs)
				}
			}
		}
	})
	return root
}

// walk visits b and everything below it in document order. A parent is visited
// before its children. The tree is never deeper than maxNesting allows.
func walk(b *block, visit func(*block)) {
	visit(b)
	for _, child := range b.children {
		walk(child, visit)
	}
}

// oneLine trims s and makes it one line. A newline can only be there because
// an entity such as &#10; stands for one.
func oneLine(s string) string {
	if strings.ContainsAny(s, "\n\r") {
		s = strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
	}
	return strings.TrimSpace(s)
}

// cutTaskMarker reports whether a list item's first paragraph opens with a task
// marker, and returns the paragraph without it.
func cutTaskMarker(s string) (state int8, rest string, ok bool) {
	if len(s) < 3 || s[0] != '[' || s[2] != ']' {
		return 0, s, false
	}
	switch s[1] {
	case ' ':
		state = taskOpen
	case 'x', 'X':
		state = taskDone
	default:
		return 0, s, false
	}
	if len(s) > 3 && s[3] != ' ' && s[3] != '\t' && s[3] != '\n' {
		return 0, s, false
	}
	return state, strings.TrimLeft(s[3:], " \t\n"), true
}

// slug turns the text of a heading into its id: lower case, every run of
// characters that are not letters or digits replaced by one hyphen, no hyphen at
// either end. Letters of every script are kept, with their combining marks.
func slug(text string) string {
	var b strings.Builder
	gap := false
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(unicode.ToLower(r))
		} else {
			gap = true
		}
	}
	if b.Len() == 0 {
		return "section"
	}
	return b.String()
}

// idSet hands out heading ids that are unique within one document.
type idSet struct {
	used map[string]bool
	next map[string]int // per slug, the last suffix tried
}

func (s *idSet) unique(base string) string {
	id := base
	for s.used[id] {
		s.next[base]++
		id = base + "-" + strconv.Itoa(s.next[base])
	}
	s.used[id] = true
	return id
}
