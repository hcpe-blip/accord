package markdown

import "strings"

// The block parser follows the algorithm of the CommonMark reference
// implementations: every line is matched against the blocks that are still open,
// then against the block starts, and what is left is text for the innermost block.

type blockKind uint8

const (
	kindDocument blockKind = iota
	kindQuote
	kindList
	kindItem
	kindParagraph
	kindHeading
	kindCode
	kindRule
	kindTable
)

const (
	// maxNesting bounds how deep block quotes and list items nest. A marker that
	// would go deeper stays paragraph text. It keeps the work per line, and the
	// recursion of everything that walks the tree, bounded on hostile input.
	maxNesting = 100

	// maxAutoCells bounds the empty cells that short table rows are padded with,
	// over a whole document. Without it a wide header and many one-cell rows give
	// output that grows with the square of the input. A row that would pass the
	// bound ends its table and becomes a paragraph. cmark-gfm has the same guard.
	maxAutoCells = 1 << 16
)

const (
	taskOpen int8 = 1
	taskDone int8 = 2
)

type listData struct {
	ordered      bool
	bullet       byte // '-', '*' or '+' of a bullet list
	delim        byte // '.' or ')' of an ordered list
	start        int
	markerOffset int
	padding      int
	tight        bool
}

type block struct {
	kind     blockKind
	parent   *block
	children []*block
	open     bool
	nesting  int // enclosing quotes and items, this block included

	// First line of the block, and the last line that is not a blank line
	// outside it. A list is tight when no two neighbours have a gap between them.
	startLine, endLine int

	lines []string // lines of a paragraph or code block while it is open
	text  string   // source of a paragraph or heading, or the literal of a code block

	level int    // heading: 1 to 6
	plain string // heading: its text without markup
	id    string // heading: its id attribute

	fenced      bool
	fenceChar   byte
	fenceLen    int
	fenceOffset int
	info        string // fenced code: the info string

	list listData // list and item

	// Item: taskOpen or taskDone when it is a task. The same on its first
	// paragraph, which is where the checkbox is drawn.
	task int8

	aligns []byte     // table: 'l', 'c', 'r' or 0 per column
	cells  [][]string // table: the source of every cell, header row first

	inlines *inline     // paragraph and heading: parsed content
	rows    [][]*inline // table: parsed cells, header row first
}

func (b *block) lastChild() *block {
	if n := len(b.children); n > 0 {
		return b.children[n-1]
	}
	return nil
}

func canContain(parent, child blockKind) bool {
	switch parent {
	case kindDocument, kindQuote, kindItem:
		return child != kindItem
	case kindList:
		return child == kindItem
	}
	return false
}

type blockParser struct {
	doc         *block
	tip         *block // innermost open block
	oldTip      *block // tip before the current line
	lastMatched *block // innermost block the current line continues
	allClosed   bool

	line   string
	lineNo int

	offset, column                   int
	nextNonspace, nextNonspaceColumn int
	indent                           int
	indented, blank                  bool
	partialTab                       bool // offset is inside a tab
	scanned                          bool // nextNonspace is known for this line

	refs      map[string]linkRef
	autoCells int
}

// parseBlocks builds the block tree of src and collects its link reference
// definitions. src has "\n" line endings and is valid UTF-8 without NUL.
func parseBlocks(src string) (*block, map[string]linkRef) {
	p := &blockParser{refs: map[string]linkRef{}}
	p.doc = &block{kind: kindDocument, open: true}
	p.tip = p.doc
	for len(src) > 0 {
		line := src
		if i := strings.IndexByte(src, '\n'); i >= 0 {
			line, src = src[:i], src[i+1:]
		} else {
			src = ""
		}
		p.lineNo++
		p.incorporate(line)
	}
	for p.tip != nil {
		p.finalize(p.tip)
	}
	return p.doc, p.refs
}

func (p *blockParser) incorporate(line string) {
	p.line = line
	p.offset, p.column = 0, 0
	p.blank, p.partialTab, p.scanned = false, false, false
	p.oldTip = p.tip

	// Which open blocks does this line continue?
	container := p.doc
	for {
		last := container.lastChild()
		if last == nil || !last.open {
			break
		}
		p.findNextNonspace()
		res := p.continueBlock(last)
		if res == contDone {
			return
		}
		if res == contFail {
			break
		}
		container = last
	}
	p.allClosed = container == p.oldTip
	p.lastMatched = container

	// Does what is left start new blocks? Not inside a code block.
	leaf := container.kind == kindCode
	for !leaf {
		p.findNextNonspace()
		if !p.indented && !maybeBlockStart(p.peekNonspace()) {
			p.advanceNextNonspace()
			break
		}
		res := p.tryStarts(container)
		if res == startNone {
			p.advanceNextNonspace()
			break
		}
		container = p.tip
		leaf = res == startLeaf
	}

	// What is left is text.
	if !p.allClosed && !p.blank && p.tip.kind == kindParagraph {
		// Lazy continuation: the line goes on with a paragraph inside blocks
		// whose markers it leaves out.
		p.addLine()
	} else {
		p.closeUnmatched()
		switch container.kind {
		case kindParagraph, kindCode:
			p.addLine()
		case kindTable:
			if p.offset < len(p.line) {
				p.addRow(container)
			}
		default:
			if p.offset < len(p.line) && !p.blank {
				p.addChild(kindParagraph)
				p.advanceNextNonspace()
				p.addLine()
			}
		}
	}

	// Record how far every block reaches. A blank line counts only for the
	// innermost fenced code block or block quote it lies in.
	reached := p.tip
	if p.blank {
		reached = container
		for reached != nil && reached.kind != kindQuote && !(reached.kind == kindCode && reached.fenced) {
			reached = reached.parent
		}
	}
	for ; reached != nil; reached = reached.parent {
		reached.endLine = p.lineNo
	}
}

const (
	contMatch = iota
	contFail
	contDone // the line closed a fenced code block and is used up
)

func (p *blockParser) continueBlock(b *block) int {
	switch b.kind {
	case kindQuote:
		if p.indented || p.peekNonspace() != '>' {
			return contFail
		}
		p.advanceNextNonspace()
		p.advanceOffset(1, false)
		if c := p.peek(); c == ' ' || c == '\t' {
			p.advanceOffset(1, true)
		}
	case kindItem:
		width := b.list.markerOffset + b.list.padding
		switch {
		case p.blank && len(b.children) == 0:
			return contFail // a blank line after an empty item ends it
		case p.indent >= width:
			p.advanceOffset(width, true)
		case p.blank:
			p.advanceNextNonspace()
		default:
			return contFail
		}
	case kindParagraph:
		if p.blank {
			return contFail
		}
	case kindTable:
		// A blank line ends a table, and so does a line without a cell.
		if p.blank || strings.Trim(p.line[p.nextNonspace:], " \t") == "|" {
			return contFail
		}
	case kindHeading, kindRule:
		return contFail
	case kindCode:
		if !b.fenced {
			switch {
			case p.indented:
				p.advanceOffset(4, true)
			case p.blank:
				p.advanceNextNonspace()
			default:
				return contFail
			}
			break
		}
		if p.indent <= 3 && p.peekNonspace() == b.fenceChar && p.closesFence(b) {
			for a := b; a != nil; a = a.parent {
				a.endLine = p.lineNo
			}
			p.finalize(b)
			return contDone
		}
		for i := b.fenceOffset; i > 0; i-- {
			if c := p.peek(); c != ' ' && c != '\t' {
				break
			}
			p.advanceOffset(1, true)
		}
	}
	return contMatch
}

func (p *blockParser) closesFence(b *block) bool {
	s := p.line[p.nextNonspace:]
	n := 0
	for n < len(s) && s[n] == b.fenceChar {
		n++
	}
	return n >= b.fenceLen && strings.Trim(s[n:], " \t") == ""
}

// maybeBlockStart reports whether a line whose first character is c can be
// anything but text. It only saves work.
func maybeBlockStart(c byte) bool {
	switch c {
	case '>', '#', '`', '~', '=', '-', '*', '_', '+', '|', ':':
		return true
	}
	return c >= '0' && c <= '9'
}

const (
	startNone      = iota
	startContainer // a quote or list item: the rest of the line may start more
	startLeaf      // a block that takes the rest of the line
)

func (p *blockParser) tryStarts(container *block) int {
	if p.blank {
		return startNone
	}
	if !p.indented {
		switch c := p.peekNonspace(); {
		case c == '>':
			if p.startQuote(container) {
				return startContainer
			}
		case c == '#':
			if p.startHeading() {
				return startLeaf
			}
		case c == '`' || c == '~':
			if p.startFence() {
				return startLeaf
			}
		}
		if p.startSetext(container) || p.startRule() {
			return startLeaf
		}
		if p.startItem(container) {
			return startContainer
		}
	}
	if p.startIndentedCode() || p.startTable(container) {
		return startLeaf
	}
	return startNone
}

func (p *blockParser) startQuote(container *block) bool {
	if container.nesting >= maxNesting {
		return false
	}
	p.advanceNextNonspace()
	p.advanceOffset(1, false)
	if c := p.peek(); c == ' ' || c == '\t' {
		p.advanceOffset(1, true)
	}
	p.closeUnmatched()
	p.addChild(kindQuote)
	return true
}

// startHeading recognises an ATX heading: one to six #, then a space or the end
// of the line. A closing run of # is dropped when a space comes before it.
func (p *blockParser) startHeading() bool {
	s := p.line[p.nextNonspace:]
	level := 0
	for level < len(s) && s[level] == '#' {
		level++
	}
	if level > 6 || (level < len(s) && s[level] != ' ' && s[level] != '\t') {
		return false
	}
	text := strings.Trim(s[level:], " \t")
	end := len(text)
	for end > 0 && text[end-1] == '#' {
		end--
	}
	if end == 0 {
		text = ""
	} else if end < len(text) && (text[end-1] == ' ' || text[end-1] == '\t') {
		text = strings.TrimRight(text[:end], " \t")
	}
	p.closeUnmatched()
	h := p.addChild(kindHeading)
	h.level = level
	h.text = text
	p.advanceOffset(len(p.line)-p.offset, false)
	return true
}

func (p *blockParser) startFence() bool {
	s := p.line[p.nextNonspace:]
	c := s[0]
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	if n < 3 {
		return false
	}
	if c == '`' && strings.IndexByte(s[n:], '`') >= 0 {
		return false // that is a code span
	}
	p.closeUnmatched()
	b := p.addChild(kindCode)
	b.fenced = true
	b.fenceChar = c
	b.fenceLen = n
	b.fenceOffset = p.indent
	p.advanceNextNonspace()
	p.advanceOffset(n, false)
	return true
}

// startSetext turns the paragraph the line continues into a heading when the
// line is an underline of = or -.
func (p *blockParser) startSetext(container *block) bool {
	if container.kind != kindParagraph {
		return false
	}
	s := p.line[p.nextNonspace:]
	c := s[0]
	if c != '=' && c != '-' {
		return false
	}
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	if strings.Trim(s[n:], " \t") != "" {
		return false
	}
	text := strings.Trim(p.stripRefDefs(strings.Join(container.lines, "\n")), " \t\n")
	if text == "" {
		// Only link reference definitions above the underline: it is not one.
		container.lines = nil
		return false
	}
	container.kind = kindHeading
	container.level = 1
	if c == '-' {
		container.level = 2
	}
	container.text = text
	container.lines = nil
	p.advanceOffset(len(p.line)-p.offset, false)
	return true
}

func (p *blockParser) startRule() bool {
	s := p.line[p.nextNonspace:]
	c := s[0]
	if c != '*' && c != '-' && c != '_' {
		return false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case c:
			n++
		case ' ', '\t':
		default:
			return false
		}
	}
	if n < 3 {
		return false
	}
	p.closeUnmatched()
	p.addChild(kindRule)
	p.advanceOffset(len(p.line)-p.offset, false)
	return true
}

func (p *blockParser) startItem(container *block) bool {
	if container.nesting >= maxNesting {
		return false
	}
	s := p.line[p.nextNonspace:]
	data := listData{markerOffset: p.indent}
	marker := 0 // length of the marker
	switch c := s[0]; {
	case c == '*' || c == '+' || c == '-':
		data.bullet = c
		marker = 1
	case c >= '0' && c <= '9':
		i := 0
		for i < len(s) && i < 9 && s[i] >= '0' && s[i] <= '9' {
			data.start = data.start*10 + int(s[i]-'0')
			i++
		}
		if i >= len(s) || (s[i] != '.' && s[i] != ')') {
			return false
		}
		if container.kind == kindParagraph && data.start != 1 {
			return false // only a list that starts at 1 interrupts a paragraph
		}
		data.ordered = true
		data.delim = s[i]
		marker = i + 1
	default:
		return false
	}
	if marker < len(s) && s[marker] != ' ' && s[marker] != '\t' {
		return false
	}
	if container.kind == kindParagraph && strings.Trim(s[marker:], " \t") == "" {
		return false // an empty item does not interrupt a paragraph
	}

	// The content starts after the marker and one to four spaces. With more
	// spaces, or nothing on the line, it starts one space after the marker.
	p.advanceNextNonspace()
	p.advanceOffset(marker, true)
	spacesColumn, spacesOffset := p.column, p.offset
	for {
		p.advanceOffset(1, true)
		c := p.peek()
		if p.column-spacesColumn >= 5 || (c != ' ' && c != '\t') {
			break
		}
	}
	spaces := p.column - spacesColumn
	if spaces >= 5 || spaces < 1 || p.offset >= len(p.line) {
		data.padding = marker + 1
		p.column, p.offset = spacesColumn, spacesOffset
		if c := p.peek(); c == ' ' || c == '\t' {
			p.advanceOffset(1, true)
		}
	} else {
		data.padding = marker + spaces
	}

	p.closeUnmatched()
	if l := p.tip; l.kind != kindList || l.list.ordered != data.ordered || l.list.bullet != data.bullet || l.list.delim != data.delim {
		p.addChild(kindList).list = data
	}
	p.addChild(kindItem).list = data
	return true
}

func (p *blockParser) startIndentedCode() bool {
	if !p.indented || p.blank || p.tip.kind == kindParagraph {
		return false
	}
	p.advanceOffset(4, true)
	p.closeUnmatched()
	p.addChild(kindCode)
	return true
}

// startTable turns the last line of the paragraph the line continues into the
// header of a table, when the line is a delimiter row with as many cells.
func (p *blockParser) startTable(container *block) bool {
	if p.indented || container.kind != kindParagraph || len(container.lines) == 0 {
		return false
	}
	aligns := parseDelimiterRow(p.line[p.nextNonspace:])
	if aligns == nil {
		return false
	}
	last := len(container.lines) - 1
	header := splitRow(container.lines[last])
	if len(header) != len(aligns) {
		return false
	}
	table := container
	if last == 0 {
		table.kind = kindTable
		table.lines = nil
	} else {
		// The lines above the header stay a paragraph.
		container.lines = container.lines[:last]
		p.finalize(container)
		table = p.addChild(kindTable)
		table.startLine = p.lineNo - 1
	}
	table.aligns = aligns
	table.cells = [][]string{header}
	p.advanceOffset(len(p.line)-p.offset, false)
	return true
}

// parseDelimiterRow returns the alignment of every column when s is the
// delimiter row of a table, nil otherwise.
func parseDelimiterRow(s string) []byte {
	s = strings.Trim(s, " \t")
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '|', '-', ':', ' ', '\t':
		default:
			return nil
		}
	}
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	if s == "" {
		return nil
	}
	var aligns []byte
	for cell := range strings.SplitSeq(s, "|") {
		cell = strings.Trim(cell, " \t")
		left := strings.HasPrefix(cell, ":")
		cell = strings.TrimPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		cell = strings.TrimSuffix(cell, ":")
		if cell == "" || strings.Trim(cell, "-") != "" {
			return nil
		}
		switch {
		case left && right:
			aligns = append(aligns, 'c')
		case left:
			aligns = append(aligns, 'l')
		case right:
			aligns = append(aligns, 'r')
		default:
			aligns = append(aligns, 0)
		}
	}
	return aligns
}

// splitRow cuts a table row into the source of its cells. A pipe at either end
// is not a cell. \| is a pipe inside a cell.
func splitRow(s string) []string {
	s = strings.Trim(s, " \t")
	s = strings.TrimPrefix(s, "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			if s[i] != '|' {
				cell.WriteByte('\\')
			}
			cell.WriteByte(s[i])
		case c == '|':
			cells = append(cells, strings.Trim(cell.String(), " \t"))
			cell.Reset()
		default:
			cell.WriteByte(c)
		}
	}
	// What follows the last pipe is a cell only when there is something there.
	if last := strings.Trim(cell.String(), " \t"); last != "" {
		cells = append(cells, last)
	}
	return cells
}

// addRow adds the rest of the line to a table as a row, cut or padded to the
// width of the header.
func (p *blockParser) addRow(table *block) {
	width := len(table.aligns)
	cells := splitRow(p.line[p.offset:])
	if len(cells) > width {
		cells = cells[:width]
	}
	if missing := width - len(cells); missing > 0 {
		if p.autoCells+missing > maxAutoCells {
			p.finalize(table)
			p.addChild(kindParagraph)
			p.addLine()
			return
		}
		p.autoCells += missing
		cells = append(cells, make([]string, missing)...)
	}
	table.cells = append(table.cells, cells)
}

func (p *blockParser) addChild(kind blockKind) *block {
	for !canContain(p.tip.kind, kind) {
		p.finalize(p.tip)
	}
	b := &block{kind: kind, parent: p.tip, open: true, nesting: p.tip.nesting, startLine: p.lineNo, endLine: p.lineNo}
	if kind == kindQuote || kind == kindItem {
		b.nesting++
	}
	p.tip.children = append(p.tip.children, b)
	for a := p.tip; a != nil; a = a.parent {
		a.endLine = p.lineNo
	}
	p.tip = b
	return b
}

// addLine gives the rest of the line to the innermost open block.
func (p *blockParser) addLine() {
	if p.partialTab {
		p.offset++ // the rest of the tab becomes spaces
		p.tip.lines = append(p.tip.lines, strings.Repeat(" ", 4-p.column%4)+p.line[p.offset:])
		return
	}
	p.tip.lines = append(p.tip.lines, p.line[p.offset:])
}

// closeUnmatched closes the blocks the current line does not continue.
func (p *blockParser) closeUnmatched() {
	if p.allClosed {
		return
	}
	for p.oldTip != p.lastMatched {
		parent := p.oldTip.parent
		p.finalize(p.oldTip)
		p.oldTip = parent
	}
	p.allClosed = true
}

func (p *blockParser) finalize(b *block) {
	b.open = false
	p.tip = b.parent
	switch b.kind {
	case kindParagraph:
		b.text = strings.Trim(p.stripRefDefs(strings.Join(b.lines, "\n")), " \t\n")
		b.lines = nil
		if b.text == "" {
			// Nothing but link reference definitions: there is no paragraph.
			siblings := b.parent.children
			for i := len(siblings) - 1; i >= 0; i-- {
				if siblings[i] == b {
					b.parent.children = append(siblings[:i], siblings[i+1:]...)
					break
				}
			}
		}
	case kindCode:
		lines := b.lines
		b.lines = nil
		if b.fenced {
			if len(lines) > 0 {
				b.info = strings.Trim(unescapeString(lines[0]), " \t")
				lines = lines[1:]
			}
		} else {
			for len(lines) > 0 && strings.Trim(lines[len(lines)-1], " \t") == "" {
				lines = lines[:len(lines)-1]
			}
		}
		if len(lines) > 0 {
			b.text = strings.Join(lines, "\n") + "\n"
		}
	case kindItem, kindList:
		// An item ends where its last block ends, and a list where its last
		// item does. A paragraph that held only link reference definitions is
		// gone by now, so a blank line before it counts as one after the item.
		b.endLine = b.startLine
		if last := b.lastChild(); last != nil {
			b.endLine = last.endLine
		}
		if b.kind == kindList {
			b.list.tight = isTight(b)
		}
	}
}

// isTight reports whether no blank line separates two items of the list, or two
// blocks directly inside one of its items.
func isTight(list *block) bool {
	for i, item := range list.children {
		if i+1 < len(list.children) && list.children[i+1].startLine > item.endLine+1 {
			return false
		}
		for j, child := range item.children {
			if j+1 < len(item.children) && item.children[j+1].startLine > child.endLine+1 {
				return false
			}
		}
	}
	return true
}

// stripRefDefs takes the link reference definitions off the start of a
// paragraph, records them, and returns what is left.
func (p *blockParser) stripRefDefs(s string) string {
	for len(s) > 0 && s[0] == '[' {
		n := parseRefDef(s, p.refs)
		if n == 0 {
			break
		}
		s = s[n:]
	}
	return s
}

func (p *blockParser) peek() byte {
	if p.offset < len(p.line) {
		return p.line[p.offset]
	}
	return 0
}

func (p *blockParser) peekNonspace() byte {
	if p.nextNonspace < len(p.line) {
		return p.line[p.nextNonspace]
	}
	return 0
}

// findNextNonspace looks past the white space at offset. Every open block asks
// for it, so the answer is kept until offset moves past it: a line of nothing
// but indentation is scanned once, not once per block.
func (p *blockParser) findNextNonspace() {
	if !p.scanned || p.offset > p.nextNonspace {
		i, column := p.offset, p.column
	loop:
		for i < len(p.line) {
			switch p.line[i] {
			case ' ':
				column++
			case '\t':
				column += 4 - column%4
			default:
				break loop
			}
			i++
		}
		p.nextNonspace = i
		p.nextNonspaceColumn = column
		p.scanned = true
	}
	p.blank = p.nextNonspace >= len(p.line)
	p.indent = p.nextNonspaceColumn - p.column
	p.indented = p.indent >= 4
}

func (p *blockParser) advanceNextNonspace() {
	p.offset = p.nextNonspace
	p.column = p.nextNonspaceColumn
	p.partialTab = false
}

// advanceOffset moves forward by count bytes, or by count columns when columns
// is set. A tab reaches to the next multiple of four columns, and moving by
// columns may stop inside one.
func (p *blockParser) advanceOffset(count int, columns bool) {
	for count > 0 && p.offset < len(p.line) {
		if p.line[p.offset] != '\t' {
			p.partialTab = false
			p.offset++
			p.column++
			count--
			continue
		}
		toTab := 4 - p.column%4
		if !columns {
			p.partialTab = false
			p.column += toTab
			p.offset++
			count--
			continue
		}
		p.partialTab = toTab > count
		step := min(count, toTab)
		p.column += step
		if !p.partialTab {
			p.offset++
		}
		count -= step
	}
}
