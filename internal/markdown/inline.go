package markdown

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The inline parser follows the CommonMark reference implementations: one pass
// over the text that keeps a stack of emphasis delimiters and a stack of open
// brackets. Its result is a flat list, in which emphasis and links are an open
// and a close node around their content, so nothing that reads it recurses.

type inlineKind uint8

const (
	inText inlineKind = iota
	inCode
	inSoftBreak
	inHardBreak
	inEmOpen
	inEmClose
	inStrongOpen
	inStrongClose
	inDelOpen
	inDelClose
	inLinkOpen
	inLinkClose
	inImageOpen
	inImageClose
	inRef
)

// inline is one node of a parsed line of text. The nodes of a line form a ring
// through a root node that holds nothing.
//
// An image is an open and a close node around what was written between its
// brackets. Whoever reads the list takes the text of those nodes as the alt
// text. Making that text when the image is parsed would copy it once for every
// image it is nested in.
type inline struct {
	kind     inlineKind
	text     string // text, code, label of a reference
	dest     string // href of a link and src of an image, both ready to emit; target of a reference
	title    string
	external bool // link to another site
	auto     bool // link nobody wrote as one: an autolink or a bare URL
	refused  bool // image whose URL is not allowed: only its alt text is shown

	prev, next *inline
}

type linkRef struct{ dest, title string }

// delimiter is a run of *, _ or ~ that may open or close emphasis.
type delimiter struct {
	ch                byte
	count             int // characters of the run not used yet
	orig              int // length of the run as written
	node              *inline
	prev, next        *delimiter
	canOpen, canClose bool
}

// bracket is a [ or ![ that may open a link or an image.
type bracket struct {
	node         *inline
	prev         *bracket
	prevDelim    *delimiter // top of the delimiter stack when it was pushed
	index        int        // offset of the text after it
	seq          int
	image        bool
	bracketAfter bool // another bracket was opened after it
}

type inlineParser struct {
	s    string
	pos  int
	root *inline
	refs map[string]linkRef

	delims   *delimiter
	brackets *bracket

	// A link cannot contain a link. Once one is made, every [ before it is dead:
	// those are the brackets numbered below linkBarrier.
	bracketSeq  int
	linkBarrier int

	// For code spans. Once a search has run to the end of the text, tickLast
	// knows where the last run of backticks of every length is, and a search for
	// a closing run that is not there costs nothing.
	tickScanned bool
	tickLast    map[int]int

	// Offset of the first ] or newline at or after the last place a typed
	// reference was looked for, so that a long line of [[ is scanned once.
	refStop int
}

// parseInlines parses the content of a paragraph, heading or table cell.
func parseInlines(s string, refs map[string]linkRef) *inline {
	root := &inline{}
	root.prev, root.next = root, root
	p := inlineParser{s: s, root: root, refs: refs, refStop: -1}
	for p.pos < len(s) {
		switch c := s[p.pos]; c {
		case '\n':
			p.newline()
		case '\\':
			p.backslash()
		case '`':
			p.backticks()
		case '*', '_', '~':
			p.delimiterRun(c)
		case '[':
			p.openBracket()
		case '!':
			p.bang()
		case ']':
			p.closeBracket()
		case '<':
			p.angle()
		case '&':
			p.entity()
		default:
			// Also 'h' and 'H', which are special only as the start of a URL.
			if end := p.bareURLAt(p.pos); end > 0 {
				p.bareURL(end)
			} else {
				p.textRun()
			}
		}
	}
	p.processEmphasis(nil)
	return root
}

func isSpecial(c byte) bool {
	switch c {
	case '\n', '\\', '`', '*', '_', '~', '[', '!', ']', '<', '&', 'h', 'H':
		return true
	}
	return false
}

func (p *inlineParser) append(n *inline) *inline {
	insertBefore(p.root, n)
	return n
}

func (p *inlineParser) appendText(s string) *inline {
	return p.append(&inline{kind: inText, text: s})
}

func insertBefore(at, n *inline) {
	n.prev, n.next = at.prev, at
	at.prev.next = n
	at.prev = n
}

func insertAfter(at, n *inline) { insertBefore(at.next, n) }

func unlink(n *inline) {
	n.prev.next = n.next
	n.next.prev = n.prev
}

// textRun takes the character at pos and everything after it that is plain text.
func (p *inlineParser) textRun() {
	s := p.s
	i := p.pos + 1
	for i < len(s) {
		c := s[i]
		if isSpecial(c) && ((c != 'h' && c != 'H') || p.bareURLAt(i) > 0) {
			break
		}
		i++
	}
	p.appendText(s[p.pos:i])
	p.pos = i
}

// newline ends a line inside a paragraph: a hard break after two spaces, a soft
// one otherwise. The spaces around it are dropped.
func (p *inlineParser) newline() {
	p.pos++
	kind := inSoftBreak
	if last := p.root.prev; last != p.root && last.kind == inText && strings.HasSuffix(last.text, " ") {
		if strings.HasSuffix(last.text, "  ") {
			kind = inHardBreak
		}
		last.text = strings.TrimRight(last.text, " ")
	}
	p.append(&inline{kind: kind})
	p.skipIndent()
}

func (p *inlineParser) skipIndent() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t') {
		p.pos++
	}
}

func (p *inlineParser) backslash() {
	s := p.s
	p.pos++
	if p.pos < len(s) {
		switch c := s[p.pos]; {
		case c == '\n':
			p.pos++
			p.append(&inline{kind: inHardBreak})
			p.skipIndent()
			return
		case isPunct(c):
			p.appendText(s[p.pos : p.pos+1])
			p.pos++
			return
		}
	}
	p.appendText(`\`)
}

// backticks reads a code span, or the backticks as text when no run of the same
// length closes it.
func (p *inlineParser) backticks() {
	s := p.s
	start := p.pos
	for p.pos < len(s) && s[p.pos] == '`' {
		p.pos++
	}
	n := p.pos - start
	end := p.findTicks(p.pos, n)
	if end < 0 {
		p.appendText(s[start:p.pos])
		return
	}
	code := strings.ReplaceAll(s[p.pos:end], "\n", " ")
	if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.Trim(code, " ") != "" {
		code = code[1 : len(code)-1]
	}
	p.append(&inline{kind: inCode, text: code})
	p.pos = end + n
}

// findTicks returns the offset of the first run of exactly n backticks at or
// after from, or -1.
func (p *inlineParser) findTicks(from, n int) int {
	s := p.s
	if p.tickScanned {
		if last, ok := p.tickLast[n]; !ok || last < from {
			return -1
		}
	}
	if p.tickLast == nil {
		p.tickLast = map[int]int{}
	}
	for i := from; i < len(s); {
		j := strings.IndexByte(s[i:], '`')
		if j < 0 {
			break
		}
		i += j
		end := i
		for end < len(s) && s[end] == '`' {
			end++
		}
		if end-i == n {
			return i
		}
		p.tickLast[end-i] = i
		i = end
	}
	p.tickScanned = true
	return -1
}

// delimiterRun reads a run of *, _ or ~ as text, and remembers it when it can
// open or close emphasis.
func (p *inlineParser) delimiterRun(c byte) {
	s := p.s
	start := p.pos
	for p.pos < len(s) && s[p.pos] == c {
		p.pos++
	}
	n := p.pos - start
	node := p.appendText(s[start:p.pos])
	if c == '~' && n > 2 {
		return // strikethrough takes one or two tildes
	}

	before, after := '\n', '\n'
	if start > 0 {
		before, _ = utf8.DecodeLastRuneInString(s[:start])
	}
	if p.pos < len(s) {
		after, _ = utf8.DecodeRuneInString(s[p.pos:])
	}
	if c == '*' && isWordRune(before) && isWordRune(after) && (unicode.IsDigit(before) || unicode.IsDigit(after)) {
		// Not CommonMark: an asterisk between a digit and a letter or digit is
		// arithmetic, so that 2*3*4 and x**2 stay as written.
		return
	}
	beforeSpace, afterSpace := unicode.IsSpace(before), unicode.IsSpace(after)
	beforePunct, afterPunct := isPunctRune(before), isPunctRune(after)
	left := !afterSpace && (!afterPunct || beforeSpace || beforePunct)
	right := !beforeSpace && (!beforePunct || afterSpace || afterPunct)
	canOpen, canClose := left, right
	if c == '_' {
		canOpen = left && (!right || beforePunct)
		canClose = right && (!left || afterPunct)
	}
	if !canOpen && !canClose {
		return
	}
	d := &delimiter{ch: c, count: n, orig: n, node: node, prev: p.delims, canOpen: canOpen, canClose: canClose}
	if p.delims != nil {
		p.delims.next = d
	}
	p.delims = d
}

func (p *inlineParser) removeDelimiter(d *delimiter) {
	if d.prev != nil {
		d.prev.next = d.next
	}
	if d.next == nil {
		p.delims = d.prev
	} else {
		d.next.prev = d.prev
	}
}

// bottomIndex names the kind of closer d is. For every kind, processEmphasis
// remembers how far down the stack it has already looked for an opener in vain.
func bottomIndex(d *delimiter) int {
	i := d.orig % 3
	if d.canOpen {
		i += 3
	}
	switch d.ch {
	case '_':
		return i
	case '*':
		return 6 + i
	}
	return 11 + d.orig // '~': 12 or 13
}

// processEmphasis pairs the delimiters above bottom on the stack, innermost
// first, and takes them all off the stack.
func (p *inlineParser) processEmphasis(bottom *delimiter) {
	var openersBottom [14]*delimiter
	for i := range openersBottom {
		openersBottom[i] = bottom
	}

	closer := p.delims
	for closer != nil && closer.prev != bottom {
		closer = closer.prev
	}
	for closer != nil {
		if !closer.canClose {
			closer = closer.next
			continue
		}
		index := bottomIndex(closer)
		opener := closer.prev
		found := false
		for opener != nil && opener != bottom && opener != openersBottom[index] {
			if opener.canOpen && opener.ch == closer.ch {
				if closer.ch == '~' {
					found = opener.count == closer.count
				} else {
					// A run that can both open and close does not pair with one
					// when their lengths add up to a multiple of three, unless
					// both lengths are multiples of three.
					odd := (closer.canOpen || opener.canClose) && closer.orig%3 != 0 && (opener.orig+closer.orig)%3 == 0
					found = !odd
				}
				if found {
					break
				}
			}
			opener = opener.prev
		}
		if !found {
			openersBottom[index] = closer.prev
			next := closer.next
			if !closer.canOpen {
				p.removeDelimiter(closer)
			}
			closer = next
			continue
		}

		use := 1
		openKind, closeKind := inEmOpen, inEmClose
		switch {
		case closer.ch == '~':
			use = closer.count
			openKind, closeKind = inDelOpen, inDelClose
		case closer.count >= 2 && opener.count >= 2:
			use = 2
			openKind, closeKind = inStrongOpen, inStrongClose
		}
		opener.count -= use
		closer.count -= use
		opener.node.text = opener.node.text[:opener.count]
		closer.node.text = closer.node.text[:closer.count]
		insertAfter(opener.node, &inline{kind: openKind})
		insertBefore(closer.node, &inline{kind: closeKind})

		// The delimiters between the two can no longer pair with anything.
		if opener.next != closer {
			opener.next = closer
			closer.prev = opener
		}
		if opener.count == 0 {
			unlink(opener.node)
			p.removeDelimiter(opener)
		}
		if closer.count == 0 {
			unlink(closer.node)
			next := closer.next
			p.removeDelimiter(closer)
			closer = next
		}
	}

	for p.delims != nil && p.delims != bottom {
		p.removeDelimiter(p.delims)
	}
}

func (p *inlineParser) openBracket() {
	if p.typedRef() {
		return
	}
	node := p.appendText("[")
	p.pos++
	p.pushBracket(node, false)
}

func (p *inlineParser) bang() {
	s := p.s
	if p.pos+1 >= len(s) || s[p.pos+1] != '[' {
		p.appendText("!")
		p.pos++
		return
	}
	if _, _, end := p.scanTypedRef(p.pos + 1); end > 0 {
		// "![[target]]" is an exclamation mark and a typed reference.
		p.appendText("!")
		p.pos++
		return
	}
	node := p.appendText("![")
	p.pos += 2
	p.pushBracket(node, true)
}

func (p *inlineParser) pushBracket(node *inline, image bool) {
	if p.brackets != nil {
		p.brackets.bracketAfter = true
	}
	p.brackets = &bracket{node: node, prev: p.brackets, prevDelim: p.delims, index: p.pos, seq: p.bracketSeq, image: image}
	p.bracketSeq++
}

// typedRef reads [[target]] or [[target|label]] at pos.
func (p *inlineParser) typedRef() bool {
	target, label, end := p.scanTypedRef(p.pos)
	if end == 0 {
		return false
	}
	p.append(&inline{kind: inRef, dest: target, text: label})
	p.pos = end
	p.linkBarrier = p.bracketSeq // it is a link: no link around it
	return true
}

// scanTypedRef returns the target and label of the typed reference that starts
// at pos, and the offset after it, or 0 when there is none. The target is any
// text without ] or newline, and not empty. The label is the target unless one
// follows the first |.
func (p *inlineParser) scanTypedRef(pos int) (target, label string, end int) {
	s := p.s
	start := pos + 2
	if start > len(s) || s[pos] != '[' || s[pos+1] != '[' {
		return "", "", 0
	}
	if p.refStop < start {
		p.refStop = len(s)
		if i := strings.IndexAny(s[start:], "]\n"); i >= 0 {
			p.refStop = start + i
		}
	}
	stop := p.refStop
	if stop+1 >= len(s) || s[stop] != ']' || s[stop+1] != ']' {
		return "", "", 0
	}
	target, label, _ = strings.Cut(s[start:stop], "|")
	target, label = strings.TrimSpace(target), strings.TrimSpace(label)
	if target == "" {
		return "", "", 0
	}
	if label == "" {
		label = target
	}
	return target, label, stop + 2
}

// closeBracket makes a link or an image of the innermost open bracket when a
// destination or a defined reference follows, and is a plain ] otherwise.
func (p *inlineParser) closeBracket() {
	s := p.s
	p.pos++
	after := p.pos
	opener := p.brackets
	if opener == nil {
		p.appendText("]")
		return
	}
	p.brackets = opener.prev
	if !opener.image && opener.seq < p.linkBarrier {
		p.appendText("]")
		return
	}

	var dest, title string
	matched := false

	// Inline: [text](destination "title")
	if after < len(s) && s[after] == '(' {
		sc := scanner{s: s, pos: after + 1}
		sc.spnl()
		if d, ok := sc.linkDestination(); ok {
			t := ""
			if sc.spnl() > 0 {
				t, _ = sc.linkTitle()
			}
			sc.spnl()
			if sc.pos < len(s) && s[sc.pos] == ')' {
				dest, title, matched = d, t, true
				p.pos = sc.pos + 1
			}
		}
	}

	// Reference: [text][label], [text][] or [text]
	if !matched {
		label, hasLabel := "", false
		n := scanLinkLabel(s, after)
		if n > 2 {
			label, hasLabel = s[after+1:after+n-1], true
		} else if !opener.bracketAfter {
			label, hasLabel = s[opener.index:after-1], true
		}
		if hasLabel && len(p.refs) > 0 && len(label) <= maxLabelBytes {
			if ref, ok := p.refs[normalizeLabel(label)]; ok {
				dest, title, matched = ref.dest, ref.title, true
				p.pos = after + n
			}
		}
	}

	if !matched {
		p.pos = after
		p.appendText("]")
		return
	}

	p.processEmphasis(opener.prevDelim)
	href, external, ok := cleanURL(dest)

	if opener.image {
		// The bracket becomes the opening node of the image.
		opener.node.kind, opener.node.text = inImageOpen, ""
		opener.node.dest, opener.node.title, opener.node.refused = href, title, !ok
		p.append(&inline{kind: inImageClose})
		return
	}

	if ok {
		// The link takes over the bare URLs and autolinks inside it.
		for n := opener.node.next; n != p.root; n = n.next {
			if n.auto {
				unlink(n)
			}
		}
		insertAfter(opener.node, &inline{kind: inLinkOpen, dest: href, title: title, external: external})
		p.append(&inline{kind: inLinkClose})
		p.linkBarrier = p.bracketSeq
	}
	unlink(opener.node)
}

// angle reads an autolink, <https://example.com> or <a@b.example>. Anything
// else that starts with < is text, raw HTML included.
func (p *inlineParser) angle() {
	if n, dest, text := scanAutolink(p.s[p.pos:]); n > 0 {
		if href, external, ok := cleanURL(dest); ok {
			p.autolink(href, text, external)
			p.pos += n
			return
		}
	}
	p.appendText("<")
	p.pos++
}

func (p *inlineParser) autolink(href, text string, external bool) {
	p.append(&inline{kind: inLinkOpen, dest: href, external: external, auto: true})
	p.appendText(text)
	p.append(&inline{kind: inLinkClose, auto: true})
}

// scanAutolink returns the length of the autolink at the start of s, which
// begins with <, its destination and its text. The length is 0 when there is none.
func scanAutolink(s string) (n int, dest, text string) {
	// A scheme of 2 to 32 characters, a colon, and no space or angle bracket.
	if len(s) > 1 && isLetter(s[1]) {
		i := 2
		for i < len(s) && i <= 32 && (isLetter(s[i]) || isDigit(s[i]) || s[i] == '+' || s[i] == '.' || s[i] == '-') {
			i++
		}
		if i > 2 && i < len(s) && s[i] == ':' {
			for i++; i < len(s) && s[i] > ' ' && s[i] != '<' && s[i] != '>' && s[i] != 0x7F; i++ {
			}
			if i < len(s) && s[i] == '>' {
				return i + 1, s[1:i], s[1:i]
			}
		}
	}

	// An email address.
	i := 1
	for i < len(s) && (isLetter(s[i]) || isDigit(s[i]) || strings.IndexByte(".!#$%&'*+/=?^_`{|}~-", s[i]) >= 0) {
		i++
	}
	if i == 1 || i >= len(s) || s[i] != '@' {
		return 0, "", ""
	}
	for {
		i++
		start := i
		for i < len(s) && (isLetter(s[i]) || isDigit(s[i]) || s[i] == '-') {
			i++
		}
		if i == start || i-start > 63 || s[start] == '-' || s[i-1] == '-' {
			return 0, "", ""
		}
		if i >= len(s) || s[i] != '.' {
			break
		}
	}
	if i < len(s) && s[i] == '>' {
		return i + 1, "mailto:" + s[1:i], s[1:i]
	}
	return 0, "", ""
}

// bareURLAt returns the offset after the bare http:// or https:// URL that
// starts at i, or 0 when there is none. The rules are GitHub's: the URL runs to
// the next space or <, and punctuation at its end is not part of it.
func (p *inlineParser) bareURLAt(i int) int {
	s := p.s
	if s[i] != 'h' && s[i] != 'H' {
		return 0
	}
	host := i
	switch {
	case hasPrefixFold(s[i:], "http://"):
		host += 7
	case hasPrefixFold(s[i:], "https://"):
		host += 8
	default:
		return 0
	}
	if i > 0 && isLetter(s[i-1]) {
		return 0 // "xhttp://" is some other scheme
	}

	// The host: letters, digits, - and _ in parts separated by periods, with no
	// underscore in the last two parts.
	end := host
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if r != '-' && r != '_' && r != '.' && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			break
		}
		end += size
	}
	name := s[host:end]
	if name == "" || name[0] == '-' || name[0] == '_' || name[0] == '.' {
		return 0
	}
	lastTwo := name
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		if dot = strings.LastIndexByte(name[:dot], '.'); dot >= 0 {
			lastTwo = name[dot:]
		}
	}
	if strings.IndexByte(lastTwo, '_') >= 0 {
		return 0
	}

	// Inside brackets the URL also ends at ], so that [http://a.example](...)
	// is still a link.
	for end < len(s) && s[end] > ' ' && s[end] != 0x7F && s[end] != '<' && (s[end] != ']' || p.brackets == nil) {
		end++
	}

	opening, closing := 0, 0
	for _, c := range []byte(s[host:end]) {
		switch c {
		case '(':
			opening++
		case ')':
			closing++
		}
	}
	for end > host {
		switch s[end-1] {
		case ')':
			// A closing parenthesis stays when the URL opens one for it.
			if closing <= opening {
				return end
			}
			closing--
			end--
		case '?', '!', '.', ',', ':', '*', '_', '~', '\'', '"':
			end--
		case ';':
			// What looks like an entity at the end is not part of the URL.
			j := end - 2
			for j > host && isLetter(s[j]) {
				j--
			}
			if j < end-2 && s[j] == '&' {
				end = j
			} else {
				end--
			}
		default:
			return end
		}
	}
	return 0
}

func (p *inlineParser) bareURL(end int) {
	text := unescapeString(p.s[p.pos:end])
	if href, external, ok := cleanURL(text); ok {
		p.autolink(href, text, external)
	} else {
		p.appendText(text)
	}
	p.pos = end
}

func (p *inlineParser) entity() {
	if n, decoded := scanEntity(p.s[p.pos:]); n > 0 {
		p.appendText(decoded)
		p.pos += n
		return
	}
	p.appendText("&")
	p.pos++
}

// scanEntity returns the length of the HTML entity at the start of s, which
// begins with &, and the text it stands for. The length is 0 when there is none.
func scanEntity(s string) (n int, decoded string) {
	if len(s) < 3 {
		return 0, ""
	}
	if s[1] == '#' {
		i, base, maxDigits := 2, 10, 7
		if s[i] == 'x' || s[i] == 'X' {
			i, base, maxDigits = 3, 16, 6
		}
		start, code := i, 0
		for ; i < len(s) && i-start < maxDigits; i++ {
			d := digitValue(s[i])
			if d >= base {
				break
			}
			code = code*base + d
		}
		if i == start || i >= len(s) || s[i] != ';' {
			return 0, ""
		}
		if code == 0 || code > unicode.MaxRune || (code >= 0xD800 && code <= 0xDFFF) {
			code = unicode.ReplacementChar
		}
		return i + 1, string(rune(code))
	}
	i := 1
	for i < len(s) && i <= 32 && (isLetter(s[i]) || isDigit(s[i])) {
		i++
	}
	if i == 1 || i >= len(s) || s[i] != ';' {
		return 0, ""
	}
	name := s[:i+1]
	decoded = html.UnescapeString(name)
	// The library also accepts a known name as the start of an unknown one:
	// "&notit;" gives "¬it;". No entity stands for text that ends in ";" and is
	// longer than the one character.
	if decoded == name || (len(decoded) > 1 && strings.HasSuffix(decoded, ";")) {
		return 0, ""
	}
	return i + 1, decoded
}

// unescapeString resolves backslash escapes and entities, for the places where
// they are not parsed as inline content: destinations, titles, info strings.
func unescapeString(s string) string {
	if strings.IndexByte(s, '\\') < 0 && strings.IndexByte(s, '&') < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && isPunct(s[i+1]):
			b.WriteByte(s[i+1])
			i += 2
			continue
		case c == '&':
			if n, decoded := scanEntity(s[i:]); n > 0 {
				b.WriteString(decoded)
				i += n
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// scanner reads the parts of a link that follow its text.
type scanner struct {
	s   string
	pos int
}

// spnl skips spaces and tabs, with at most one newline among them, and returns
// how many characters it skipped.
func (sc *scanner) spnl() int {
	start := sc.pos
	newline := false
	for sc.pos < len(sc.s) {
		c := sc.s[sc.pos]
		if c == '\n' && !newline {
			newline = true
		} else if c != ' ' && c != '\t' {
			break
		}
		sc.pos++
	}
	return sc.pos - start
}

// maxParens bounds the nesting of parentheses in a link destination, as cmark
// does. It also bounds the work on a line of unclosed "[a](".
const maxParens = 32

// linkDestination reads <a destination in angle brackets> or one without
// spaces, in which parentheses must balance.
func (sc *scanner) linkDestination() (string, bool) {
	s := sc.s
	if sc.pos < len(s) && s[sc.pos] == '<' {
		for i := sc.pos + 1; i < len(s); i++ {
			switch s[i] {
			case '>':
				dest := s[sc.pos+1 : i]
				sc.pos = i + 1
				return unescapeString(dest), true
			case '<', '\n':
				return "", false
			case '\\':
				i++
				if i >= len(s) || s[i] == '\n' {
					return "", false
				}
			}
		}
		return "", false
	}
	i := sc.pos
	depth := 0
loop:
	for i < len(s) {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && isPunct(s[i+1]):
			i++
		case c == '(':
			depth++
			if depth > maxParens {
				return "", false
			}
		case c == ')':
			if depth == 0 {
				break loop
			}
			depth--
		case c <= ' ' || c == 0x7F:
			break loop
		}
		i++
	}
	if depth != 0 || (i == sc.pos && (i >= len(s) || s[i] != ')')) {
		return "", false
	}
	dest := s[sc.pos:i]
	sc.pos = i
	return unescapeString(dest), true
}

// linkTitle reads a title in "double quotes", 'single quotes' or (parentheses).
func (sc *scanner) linkTitle() (string, bool) {
	s := sc.s
	if sc.pos >= len(s) {
		return "", false
	}
	open := s[sc.pos]
	closing := open
	switch open {
	case '"', '\'':
	case '(':
		closing = ')'
	default:
		return "", false
	}
	for i := sc.pos + 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == closing:
			title := s[sc.pos+1 : i]
			sc.pos = i + 1
			return unescapeString(title), true
		case c == '\\':
			i++
		case c == '(' && open == '(':
			return "", false
		}
	}
	return "", false
}

// lineEnd skips spaces up to the end of the line and the newline, and reports
// whether nothing else was in the way.
func (sc *scanner) lineEnd() bool {
	i := sc.pos
	for i < len(sc.s) && (sc.s[i] == ' ' || sc.s[i] == '\t') {
		i++
	}
	if i < len(sc.s) && sc.s[i] != '\n' {
		return false
	}
	sc.pos = min(i+1, len(sc.s))
	return true
}

// A link label holds at most 999 characters.
const (
	maxLabelChars = 999
	maxLabelBytes = maxLabelChars * utf8.UTFMax
)

// scanLinkLabel returns the length of the link label at pos, brackets included,
// or 0. A label holds no bracket that is not escaped.
func scanLinkLabel(s string, pos int) int {
	if pos >= len(s) || s[pos] != '[' {
		return 0
	}
	chars := 0
	for i := pos + 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == ']':
			return i + 1 - pos
		case c == '[':
			return 0
		case c == '\\':
			i++
			chars++
		case utf8.RuneStart(c):
			chars++
		}
		if chars > maxLabelChars {
			return 0
		}
	}
	return 0
}

// normalizeLabel makes two labels equal when they match: case and the amount of
// white space do not count.
func normalizeLabel(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.ToUpper(strings.ReplaceAll(s, "ß", "ss"))
}

// parseRefDef reads one link reference definition, [label]: destination "title",
// at the start of s. It records it unless the label is already defined, and
// returns its length, or 0 when s does not start with one.
func parseRefDef(s string, refs map[string]linkRef) int {
	n := scanLinkLabel(s, 0)
	if n == 0 || n >= len(s) || s[n] != ':' {
		return 0
	}
	label := normalizeLabel(s[1 : n-1])
	if label == "" {
		return 0
	}
	sc := scanner{s: s, pos: n + 1}
	sc.spnl()
	if sc.pos >= len(s) {
		return 0
	}
	dest, ok := sc.linkDestination()
	if !ok {
		return 0
	}

	// A title must end its line. When it does not, the definition may still
	// end at the destination, and the would-be title is the next paragraph.
	afterDest := sc.pos
	title, hasTitle := "", false
	if sc.spnl() > 0 {
		title, hasTitle = sc.linkTitle()
	}
	if !hasTitle || !sc.lineEnd() {
		title = ""
		sc.pos = afterDest
		if !sc.lineEnd() {
			return 0
		}
	}
	if _, defined := refs[label]; !defined {
		refs[label] = linkRef{dest: dest, title: title}
	}
	return sc.pos
}

// plainText returns the text of a parsed line without its markup. A line break
// is a space, an image its alt text, a typed reference its label.
func plainText(root *inline) string {
	var b strings.Builder
	for n := root.next; n != root; n = n.next {
		switch n.kind {
		case inText, inCode, inRef:
			b.WriteString(n.text)
		case inSoftBreak, inHardBreak:
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// altText returns the alt text of the image that opens at open, and the node
// after the one that closes it. Images inside it give their own alt text.
func altText(open, root *inline) (string, *inline) {
	var b strings.Builder
	depth := 1
	n := open.next
	for ; n != root && depth > 0; n = n.next {
		switch n.kind {
		case inText, inCode, inRef:
			b.WriteString(n.text)
		case inSoftBreak, inHardBreak:
			b.WriteByte(' ')
		case inImageOpen:
			depth++
		case inImageClose:
			depth--
		}
	}
	return b.String(), n
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isPunct reports whether c is ASCII punctuation: what a backslash can escape.
func isPunct(c byte) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

// isPunctRune reports whether r counts as punctuation next to an emphasis
// delimiter: Unicode punctuation and symbols.
func isPunctRune(r rune) bool {
	if r < utf8.RuneSelf {
		return isPunct(byte(r))
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// digitValue returns the value of a hexadecimal digit, or 16.
func digitValue(c byte) int {
	switch {
	case isDigit(c):
		return int(c - '0')
	case c|0x20 >= 'a' && c|0x20 <= 'f':
		return int(c|0x20-'a') + 10
	}
	return 16
}

// hasPrefixFold is strings.HasPrefix for a lower-case ASCII prefix, whatever the
// case of s.
func hasPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c |= 0x20
		}
		if c != prefix[i] {
			return false
		}
	}
	return true
}
