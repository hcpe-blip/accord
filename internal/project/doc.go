package project

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Doc is a page of end-user documentation under accord/docs. A page names what
// it describes, under `covers:` or inline as [[kind:path]]. That is what lets the
// rules say which pages have to be read again when the system changes.
type Doc struct {
	Slug    string // path under accord/docs without .md
	File    string
	Title   string
	Summary string
	Order   int
	Covers  []ref.Ref
	Body    string    // Markdown
	Refs    []ref.Ref // covers and inline references, each once

	refLines map[ref.Ref]int
}

var docSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*(/[a-z0-9][a-z0-9_-]*)*$`)

const docKeys = "title, summary, order, covers"

func parseDoc(file, slug string, data []byte) (*Doc, []Finding) {
	var fs []Finding
	report := func(line int, msg, fix string) {
		fs = append(fs, Finding{Rule: RuleFormat, Severity: Error, File: file, Line: line, Message: msg, Fix: fix})
	}
	if !docSlug.MatchString(slug) {
		report(0, "the file name is not a page name", "Use lower-case letters, digits and dashes, such as borrowing-a-tool.md.")
		return nil, fs
	}
	fmLines, body, bodyLine, err := splitFrontMatter(string(data))
	if err != nil {
		le := err.(lineError)
		report(le.line, le.msg, "Start the page with a front matter block that has at least `title:`.")
		return nil, fs
	}
	fm, err := parseFrontMatter(fmLines)
	if err != nil {
		le := err.(lineError)
		report(le.line, le.msg, "")
		return nil, fs
	}
	r := newReader(fm)
	d := &Doc{Slug: slug, File: file, Body: strings.TrimSpace(body), refLines: map[ref.Ref]int{}}
	d.Title = r.text("title")
	d.Summary = r.text("summary")
	if o := r.text("order"); o != "" {
		n, err := strconv.Atoi(o)
		if err != nil {
			report(r.line("order"), fmt.Sprintf("order is %q, not a number", o), "")
		}
		d.Order = n
	}
	seen := map[ref.Ref]bool{}
	add := func(s string, line int) {
		parsed, err := ref.Parse(s)
		if err != nil {
			report(line, err.Error(), "")
			return
		}
		if !seen[parsed] {
			seen[parsed] = true
			d.Refs = append(d.Refs, parsed)
			d.refLines[parsed] = line
		}
	}
	for _, s := range r.list("covers") {
		before := len(d.Refs)
		add(s, r.line("covers"))
		if len(d.Refs) > before {
			d.Covers = append(d.Covers, d.Refs[len(d.Refs)-1])
		}
	}
	for _, le := range r.done(docKeys) {
		report(le.line, le.msg, "")
	}
	if d.Title == "" {
		report(r.line("title"), "the page has no title", "Add `title:` to the front matter.")
	}
	for _, in := range inlineRefs(body, bodyLine) {
		add(in.target, in.line)
	}
	return d, fs
}

type inlineRef struct {
	target string
	line   int
}

// inlineRefs finds [[target]] and [[target|label]] in Markdown, outside code
// blocks and code spans.
func inlineRefs(body string, firstLine int) []inlineRef {
	var out []inlineRef
	var fence string
	for i, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if fence == "" {
			if f := fenceOpen(trimmed); f != "" {
				fence = f
				continue
			}
		} else {
			if fenceClose(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			continue // an indented code block, or close enough that a reference there is not prose
		}
		inCode := false
		for j := 0; j < len(line); j++ {
			switch {
			case line[j] == '`':
				inCode = !inCode
			case !inCode && strings.HasPrefix(line[j:], "[["):
				end := strings.Index(line[j:], "]]")
				if end < 0 {
					continue
				}
				target, _, _ := strings.Cut(line[j+2:j+end], "|")
				if target = strings.TrimSpace(target); target != "" {
					out = append(out, inlineRef{target, firstLine + i})
				}
				j += end + 1
			}
		}
	}
	return out
}
