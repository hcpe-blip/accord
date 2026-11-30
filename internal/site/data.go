// Package site turns a project into the interface people look at: one JSON
// document that the page draws, a static build of it for hosting, and a local
// server that keeps it fresh.
package site

import (
	"fmt"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/markdown"
	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/project"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Data is everything the page shows. The page computes nothing about the
// project itself: what is stale, what is planned and what a change means are
// all decided here, by the same code that `accord check` runs.
type Data struct {
	Accord    int                 `json:"accord"`
	Project   ProjectInfo         `json:"project"`
	Mode      string              `json:"mode"` // "static" for a build, "local" under `accord serve`
	CanDecide bool                `json:"canDecide"`
	Deciders  []Person            `json:"deciders"`
	Model     DataModel           `json:"model"`
	Charts    []Chart             `json:"charts"`
	API       API                 `json:"api"`
	Decisions []Decision          `json:"decisions"`
	ADRs      []ADR               `json:"adrs"`
	Docs      []Doc               `json:"docs"`
	Work      []WorkItem          `json:"work"`
	Elements  map[string]*Element `json:"elements"`
	Findings  []project.Finding   `json:"findings"`
	Problems  int                 `json:"problems"`
}

type ProjectInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	RepoURL     string `json:"repoUrl,omitempty"`
	Branch      string `json:"branch,omitempty"`
}

type Person struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// Pending is a change that is not in the system yet, hung on the element it changes.
type Pending struct {
	Decision    string            `json:"decision"`
	Option      string            `json:"option,omitempty"`
	Recommended bool              `json:"recommended,omitempty"`
	Phase       string            `json:"phase"` // drafted or planned
	Op          string            `json:"op"`    // add, change or remove
	To          map[string]string `json:"to,omitempty"`
}

type DataModel struct {
	Entities  []Entity   `json:"entities"`
	Relations []Relation `json:"relations"`
	Layout    Layout     `json:"layout"`
	RowH      float64    `json:"rowH"`
	HeaderH   float64    `json:"headerH"`
}

type Entity struct {
	Ref         string    `json:"ref"`
	Name        string    `json:"name"`
	Schema      string    `json:"schema,omitempty"`
	Table       string    `json:"table"`
	Kind        string    `json:"kind,omitempty"`
	Description string    `json:"description,omitempty"`
	Ghost       bool      `json:"ghost,omitempty"` // not in the system yet: a pending change adds it
	Fields      []Field   `json:"fields"`
	Pending     []Pending `json:"pending,omitempty"`
}

type Field struct {
	Ref         string    `json:"ref"`
	Name        string    `json:"name"`
	Type        string    `json:"type,omitempty"`
	Nullable    bool      `json:"nullable,omitempty"`
	Key         bool      `json:"key,omitempty"`
	Default     string    `json:"default,omitempty"`
	References  string    `json:"references,omitempty"`
	Description string    `json:"description,omitempty"`
	Ghost       bool      `json:"ghost,omitempty"`
	Pending     []Pending `json:"pending,omitempty"`
}

// Relation is a line in the data model diagram: a foreign key, or a view reading a table.
type Relation struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // "key" or "reads"
	From    string    `json:"from"` // the referring field, or the reader
	To      string    `json:"to"`   // the field referred to, or what is read
	Why     string    `json:"why,omitempty"`
	Path    string    `json:"path"`
	Pending []Pending `json:"pending,omitempty"`
	Ghost   bool      `json:"ghost,omitempty"`
}

// Layout holds where things are drawn. The page only draws: positions come from here.
type Layout struct {
	W     float64         `json:"w"`
	H     float64         `json:"h"`
	Nodes map[string]Rect `json:"nodes"`
}

type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type Chart struct {
	Ref         string       `json:"ref"`
	Name        string       `json:"name"`
	Title       string       `json:"title"`
	Version     string       `json:"version,omitempty"`
	File        string       `json:"file,omitempty"`
	Initial     string       `json:"initial,omitempty"`
	States      []State      `json:"states"`
	Transitions []Transition `json:"transitions"`
	Layout      Layout       `json:"layout"`
	Start       *Rect        `json:"start,omitempty"`     // the dot that marks where the chart begins
	StartPath   string       `json:"startPath,omitempty"` // from the dot to the first state
	Pending     []Pending    `json:"pending,omitempty"`
}

type State struct {
	Ref         string    `json:"ref"`
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Kind        string    `json:"kind"`
	Parent      string    `json:"parent,omitempty"`
	Description string    `json:"description,omitempty"`
	Entry       string    `json:"entry,omitempty"`
	Exit        string    `json:"exit,omitempty"`
	Compound    bool      `json:"compound,omitempty"`
	Ghost       bool      `json:"ghost,omitempty"`
	Pending     []Pending `json:"pending,omitempty"`
}

type Transition struct {
	Ref         string    `json:"ref"`
	From        string    `json:"from"`
	Event       string    `json:"event,omitempty"`
	Label       string    `json:"label,omitempty"`
	To          string    `json:"to,omitempty"`
	Cond        string    `json:"cond,omitempty"`
	Description string    `json:"description,omitempty"`
	Ghost       bool      `json:"ghost,omitempty"`
	Pending     []Pending `json:"pending,omitempty"`
	Paths       []string  `json:"paths,omitempty"` // one per target
	LabelAt     *Rect     `json:"labelAt,omitempty"`
	LabelText   float64   `json:"labelText,omitempty"` // how much of the label box the text takes: the rest is for revision marks
}

type API struct {
	Title       string     `json:"title,omitempty"`
	Version     string     `json:"version,omitempty"`
	Description string     `json:"description,omitempty"`
	Spec        string     `json:"spec,omitempty"`
	File        string     `json:"file,omitempty"`
	Endpoints   []Endpoint `json:"endpoints"`
	Schemas     []Schema   `json:"schemas"`
}

type Endpoint struct {
	Ref         string           `json:"ref"`
	Method      string           `json:"method"`
	Path        string           `json:"path"`
	Summary     string           `json:"summary,omitempty"`
	Description string           `json:"description,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	Deprecated  bool             `json:"deprecated,omitempty"`
	Params      []model.Param    `json:"params,omitempty"`
	Request     string           `json:"request,omitempty"`
	Responses   []model.Response `json:"responses,omitempty"`
	Ghost       bool             `json:"ghost,omitempty"`
	Pending     []Pending        `json:"pending,omitempty"`
}

type Schema struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Properties  []model.Property `json:"properties"`
}

type Decision struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Class          string   `json:"class"`
	Status         string   `json:"status"`
	Effective      string   `json:"effective"`
	Phase          string   `json:"phase,omitempty"`
	File           string   `json:"file"`
	Raised         string   `json:"raised"`
	RaisedBy       string   `json:"raisedBy"`
	Decider        string   `json:"decider,omitempty"`
	Recommended    string   `json:"recommended,omitempty"`
	Decided        string   `json:"decided,omitempty"`
	DecidedBy      string   `json:"decidedBy,omitempty"`
	DecidedOn      string   `json:"decidedOn,omitempty"`
	BuildsOn       []string `json:"buildsOn,omitempty"`
	BuildsOnADRs   []string `json:"buildsOnAdrs,omitempty"`
	Supersedes     []string `json:"supersedes,omitempty"`
	SupersededBy   string   `json:"supersededBy,omitempty"`
	Stale          []string `json:"stale,omitempty"` // why it has to be looked at again
	Question       string   `json:"question,omitempty"`
	Context        string   `json:"context,omitempty"`
	Recommendation string   `json:"recommendation,omitempty"`
	Outcome        string   `json:"outcome,omitempty"`
	Notes          string   `json:"notes,omitempty"`
	WhatChanged    string   `json:"whatChanged,omitempty"`
	Why            string   `json:"why,omitempty"`
	Summary        string   `json:"summary,omitempty"` // the question in plain text, for lists
	Options        []Option `json:"options,omitempty"`
	Changes        []Change `json:"changes,omitempty"` // those in force: the chosen option's, or a notice's
	Landed         int      `json:"landed"`
	Affects        []string `json:"affects,omitempty"`
	Impact         []string `json:"impact,omitempty"`
	Ready          bool     `json:"ready,omitempty"` // open, and nothing stands in the way of deciding it
	Work           []string `json:"work,omitempty"`  // the work items that need it
}

// WorkItem is one piece of work to build, with the decisions it needs.
type WorkItem struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	File       string     `json:"file"`
	Blocked    bool       `json:"blocked,omitempty"` // ready or doing, and waiting for a decision
	Problem    bool       `json:"problem,omitempty"` // a rule objects to it
	Needs      []WorkNeed `json:"needs,omitempty"`
	Covers     []string   `json:"covers,omitempty"`
	Context    []string   `json:"context,omitempty"`
	ReadyBy    string     `json:"readyBy,omitempty"`
	ReadyOn    string     `json:"readyOn,omitempty"`
	Goal       string     `json:"goal"`
	DoneWhen   string     `json:"doneWhen"`
	OutOfScope string     `json:"outOfScope"`
	Log        string     `json:"log,omitempty"`
	Summary    string     `json:"summary,omitempty"` // the goal in plain text, for lists
}

// WorkNeed is a decision a work item needs, and whether it is settled.
type WorkNeed struct {
	ID        string `json:"id"`
	Effective string `json:"effective"`
	Waiting   bool   `json:"waiting,omitempty"` // not decided yet
}

// ADR is an architecture decision record: an engineering decision, shown for
// the record and signed off by a decider like any other decision.
type ADR struct {
	ID           string             `json:"id"`
	Title        string             `json:"title"`
	Status       string             `json:"status"`    // proposed, accepted or rejected
	Effective    string             `json:"effective"` // the same, or superseded
	SupersededBy string             `json:"supersededBy,omitempty"`
	Supersedes   []string           `json:"supersedes,omitempty"`
	Date         string             `json:"date"`
	Deciders     []string           `json:"deciders"`
	DecidedBy    string             `json:"decidedBy,omitempty"`
	DecidedOn    string             `json:"decidedOn,omitempty"`
	Note         string             `json:"note,omitempty"`
	Fields       []project.ADRField `json:"fields"`
	HTML         string             `json:"html"`
	Summary      string             `json:"summary,omitempty"`
	File         string             `json:"file"`
	Decisions    []string           `json:"decisions,omitempty"` // decisions that build on it
	Ready        bool               `json:"ready,omitempty"`     // proposed, and nothing stands in the way of deciding it
}

type Option struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Body    string   `json:"body"`
	Changes []Change `json:"changes,omitempty"`
}

// Change is one change of a decision, with a sentence that says it in words.
type Change struct {
	Op     string            `json:"op"`
	Ref    string            `json:"ref"`
	Text   string            `json:"text"`
	To     map[string]string `json:"to,omitempty"`
	Landed bool              `json:"landed,omitempty"`
}

type Doc struct {
	Slug     string             `json:"slug"`
	Title    string             `json:"title"`
	Summary  string             `json:"summary,omitempty"`
	File     string             `json:"file"`
	HTML     string             `json:"html"`
	Headings []markdown.Heading `json:"headings,omitempty"`
	Covers   []string           `json:"covers,omitempty"`
	Stale    []string           `json:"stale,omitempty"`
}

// Element is the index entry for anything that can be clicked: what it is, and
// everything that is connected to it.
type Element struct {
	Kind        string            `json:"kind"`
	Label       string            `json:"label"`
	Where       string            `json:"where,omitempty"` // the page that shows it, as a route
	Attrs       map[string]string `json:"attrs,omitempty"`
	Ghost       bool              `json:"ghost,omitempty"`
	Decisions   []string          `json:"decisions,omitempty"`
	Docs        []string          `json:"docs,omitempty"`
	DependsOn   []Dep             `json:"dependsOn,omitempty"`
	NeededBy    []string          `json:"neededBy,omitempty"`
	Stale       []string          `json:"stale,omitempty"`
	Unaccounted []string          `json:"unaccounted,omitempty"`
}

type Dep struct {
	Ref     string `json:"ref"`
	Why     string `json:"why,omitempty"`
	Changed bool   `json:"changed,omitempty"`
}

type builder struct {
	p       *project.Project
	res     *project.Result
	d       *Data
	pending map[ref.Ref][]Pending
	added   map[ref.Ref]map[string]string // elements that only pending changes add, with their attributes
	order   []ref.Ref                     // the added elements, in the order the decisions list them
}

// Build assembles the page's data from a project and what the rules say about it.
func Build(p *project.Project, res *project.Result) (*Data, error) {
	b := &builder{p: p, res: res, pending: map[ref.Ref][]Pending{}, added: map[ref.Ref]map[string]string{}}
	b.d = &Data{
		Accord: 1,
		Mode:   "static",
		Project: ProjectInfo{
			Name:        p.Config.Project,
			Description: p.Config.Description,
			RepoURL:     strings.TrimRight(p.Config.Repository.URL, "/"),
			Branch:      p.Config.Repository.Branch,
		},
		Elements: map[string]*Element{},
		Findings: res.Findings,
	}
	if b.d.Findings == nil {
		b.d.Findings = []project.Finding{}
	}
	for _, f := range res.Findings {
		if f.Severity == project.Error {
			b.d.Problems++
		}
	}
	for _, d := range p.Config.Deciders {
		b.d.Deciders = append(b.d.Deciders, Person{d.Name, d.Role})
	}
	b.collectPending()
	if err := b.dataModel(); err != nil {
		return nil, fmt.Errorf("drawing the data model: %w", err)
	}
	if err := b.charts(); err != nil {
		return nil, fmt.Errorf("drawing the statecharts: %w", err)
	}
	b.api()
	b.decisions()
	b.adrs()
	b.docs()
	b.work()
	b.connections()
	return b.d, nil
}

// collectPending hangs every change that is not in the system yet on its element.
func (b *builder) collectPending() {
	note := func(d *project.Decision, option string, recommended bool, phase string, op project.Op) {
		b.pending[op.Ref] = append(b.pending[op.Ref], Pending{Decision: d.ID, Option: option, Recommended: recommended, Phase: phase, Op: string(op.Kind), To: op.To})
		if op.Kind == project.Add && !b.p.Current.Has(op.Ref) {
			if _, seen := b.added[op.Ref]; !seen {
				b.added[op.Ref] = op.To
				b.order = append(b.order, op.Ref)
			}
		}
	}
	for _, d := range b.p.Decisions {
		st := b.res.Decisions[d.ID]
		switch {
		case d.Class == project.ClassDecide && d.Status == project.StatusOpen:
			// The recommended option first, so that it is the one drawn when two options add the same thing differently.
			opts := append([]project.Option(nil), d.Options...)
			sort.SliceStable(opts, func(i, j int) bool { return opts[i].ID == d.Recommended && opts[j].ID != d.Recommended })
			for _, o := range opts {
				for _, op := range o.Ops {
					note(d, o.ID, o.ID == d.Recommended, project.PhaseDrafted, op)
				}
			}
		case st.Phase == project.PhasePlanned:
			for _, c := range st.Changes {
				if !c.Landed {
					note(d, d.Decided, false, project.PhasePlanned, c.Op)
				}
			}
		}
	}
}

func (b *builder) element(r ref.Ref, label, where string, attrs map[string]string, ghost bool) {
	b.d.Elements[string(r)] = &Element{Kind: string(r.Kind()), Label: label, Where: where, Attrs: attrs, Ghost: ghost}
}

func (b *builder) api() {
	a := &b.d.API
	info := b.p.Model.API
	a.Title, a.Version, a.Description, a.Spec, a.File = info.Title, info.Version, info.Description, info.Spec, info.File
	for _, e := range b.p.Model.Endpoints {
		r := ref.EndpointOf(e.Method, e.Path)
		a.Endpoints = append(a.Endpoints, Endpoint{
			Ref: string(r), Method: e.Method, Path: e.Path, Summary: e.Summary, Description: e.Description,
			Tags: e.Tags, Deprecated: e.Deprecated, Params: e.Params, Request: e.Request.Type, Responses: e.Responses,
			Pending: b.pending[r],
		})
		attrs, _ := b.p.Current.Attrs(r)
		b.element(r, e.Method+" "+e.Path, "/api", attrs, false)
	}
	for _, r := range b.order {
		if r.Kind() != ref.Endpoint {
			continue
		}
		method, path := ref.EndpointParts(r)
		to := b.added[r]
		a.Endpoints = append(a.Endpoints, Endpoint{Ref: string(r), Method: method, Path: path, Summary: to["summary"], Description: to["description"], Ghost: true, Pending: b.pending[r]})
		b.element(r, method+" "+path, "/api", to, true)
	}
	sort.SliceStable(a.Endpoints, func(i, j int) bool {
		if a.Endpoints[i].Path != a.Endpoints[j].Path {
			return a.Endpoints[i].Path < a.Endpoints[j].Path
		}
		return a.Endpoints[i].Method < a.Endpoints[j].Method
	})
	for _, s := range b.p.Model.Schemas {
		a.Schemas = append(a.Schemas, Schema{Name: s.Name, Description: s.Description, Properties: s.Properties})
	}
	if a.Endpoints == nil {
		a.Endpoints = []Endpoint{}
	}
	if a.Schemas == nil {
		a.Schemas = []Schema{}
	}
}

func (b *builder) decisions() {
	for _, d := range b.p.Decisions {
		st := b.res.Decisions[d.ID]
		out := Decision{
			ID: d.ID, Title: d.Title, Class: d.Class, Status: d.Status, Effective: st.Effective, Phase: st.Phase, File: d.File,
			Raised: d.Raised, RaisedBy: d.RaisedBy, Decider: d.Decider, Recommended: d.Recommended,
			Decided: d.Decided, DecidedBy: d.DecidedBy, DecidedOn: d.DecidedOn,
			BuildsOn: d.BuildsOn, BuildsOnADRs: d.BuildsOnADRs, Supersedes: d.Supersedes, SupersededBy: st.SupersededBy,
			Question: markdown.Render(d.Question), Context: markdown.Render(d.Context),
			Recommendation: markdown.Render(d.Recommendation), Outcome: markdown.Render(d.Outcome), Notes: markdown.Render(d.Notes),
			WhatChanged: markdown.Render(d.WhatChanged), Why: markdown.Render(d.Why),
			Landed: st.Landed,
		}
		out.Summary = firstSentence(markdown.PlainText(d.Question))
		if d.Class == project.ClassNotify {
			out.Summary = firstSentence(markdown.PlainText(d.WhatChanged))
		}
		for _, o := range d.Options {
			opt := Option{ID: o.ID, Title: o.Title, Body: markdown.Render(o.Body)}
			for _, op := range o.Ops {
				opt.Changes = append(opt.Changes, b.change(op, false))
			}
			out.Options = append(out.Options, opt)
		}
		for _, c := range st.Changes {
			out.Changes = append(out.Changes, b.change(c.Op, c.Landed))
		}
		for _, r := range d.Affects {
			out.Affects = append(out.Affects, string(r))
		}
		for _, r := range d.Impact() {
			out.Impact = append(out.Impact, string(r))
		}
		subject := ref.DecisionOf(d.ID)
		out.Stale = b.staleReasons(subject)
		if d.Status == project.StatusOpen {
			out.Ready = true
			for _, f := range b.res.Findings {
				if f.Severity == project.Error && (f.File == d.File || f.Subject == string(subject)) {
					out.Ready = false
				}
			}
		}
		b.d.Decisions = append(b.d.Decisions, out)
		b.d.Elements[string(subject)] = &Element{Kind: "decision", Label: d.ID + " " + d.Title, Where: "/decisions/" + d.ID}
	}
	if b.d.Decisions == nil {
		b.d.Decisions = []Decision{}
	}
}

func (b *builder) staleReasons(subject ref.Ref) []string {
	var out []string
	for _, dep := range b.res.Stale[subject] {
		switch {
		case dep.On.Kind() == ref.Decision:
			out = append(out, fmt.Sprintf("Decision %s is now %s.", dep.On.Path(), dep.Now))
		case dep.Now == model.Absent:
			out = append(out, fmt.Sprintf("%s was removed.", b.name(dep.On)))
		default:
			out = append(out, fmt.Sprintf("%s changed.", b.name(dep.On)))
		}
	}
	return out
}

// name says what a reference points at in words a stakeholder uses.
func (b *builder) name(r ref.Ref) string {
	p := r.Path()
	switch r.Kind() {
	case ref.Entity:
		return "The " + kindWord(b.attr(r, "kind")) + " " + p
	case ref.Field:
		parent, _ := r.Parent()
		return "The field " + r.Name() + " of " + parent.Path()
	case ref.Chart:
		return "The " + humanize(p) + " process"
	case ref.State:
		parent, _ := r.Parent()
		return "The state " + humanize(r.Name()) + " of the " + humanize(parent.Path()) + " process"
	case ref.Transition:
		chart, from, event, to := ref.TransitionParts(r)
		return fmt.Sprintf("The move from %s to %s on %s in the %s process", humanize(from), humanize(to), event, humanize(chart))
	case ref.Endpoint:
		return "The endpoint " + p
	case ref.Doc:
		if d, ok := b.p.Doc(p); ok {
			return "The page “" + d.Title + "”"
		}
	case ref.Decision:
		return "Decision " + p
	}
	return string(r)
}

func (b *builder) attr(r ref.Ref, name string) string {
	if a, ok := b.p.Current.Attrs(r); ok {
		return a[name]
	}
	return b.added[r][name]
}

func kindWord(kind string) string {
	if kind == "view" {
		return "view"
	}
	return "table"
}

// change puts one op into a sentence.
func (b *builder) change(op project.Op, landed bool) Change {
	c := Change{Op: string(op.Kind), Ref: string(op.Ref), To: op.To, Landed: landed}
	r := op.Ref
	what := lowerFirst(b.name(r))
	switch op.Kind {
	case project.Add:
		c.Text = "Add " + what
		if r.Kind() == ref.Field {
			detail := op.To["type"]
			if op.To["nullable"] == "true" {
				detail += ", optional"
			}
			if op.To["references"] != "" {
				detail += ", points at " + op.To["references"]
			}
			if detail != "" {
				c.Text += " (" + detail + ")"
			}
		}
	case project.Remove:
		c.Text = "Remove " + what
	default:
		keys := make([]string, 0, len(op.To))
		for k := range op.To {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		c.Text = "Change the " + strings.Join(keys, " and ") + " of " + what
	}
	return c
}

func (b *builder) adrs() {
	for _, a := range b.p.ADRs {
		st := b.res.ADRs[a.ID]
		out := ADR{
			ID: a.ID, Title: a.Title, Status: a.Status, Effective: st.Effective, SupersededBy: st.SupersededBy,
			Supersedes: a.Supersedes, Date: a.Date, Deciders: a.Deciders, DecidedBy: a.DecidedBy, DecidedOn: a.DecidedOn,
			Note: a.Note, Fields: a.Fields, HTML: markdown.Render(a.Body), File: a.File,
			Summary: firstSentence(markdown.PlainText(contextOf(a.Body))),
		}
		if out.Deciders == nil {
			out.Deciders = []string{}
		}
		for _, d := range b.p.Decisions {
			for _, id := range d.BuildsOnADRs {
				if id == a.ID {
					out.Decisions = append(out.Decisions, d.ID)
				}
			}
		}
		if a.Status == project.ADRProposed {
			out.Ready = len(a.Deciders) > 0
			for _, f := range b.res.Findings {
				if f.Severity == project.Error && (f.File == a.File || f.Subject == "adr:"+a.ID) {
					out.Ready = false
				}
			}
		}
		b.d.ADRs = append(b.d.ADRs, out)
		b.d.Elements[string(ref.ADROf(a.ID))] = &Element{Kind: "adr", Label: "ADR " + a.ID + " " + a.Title, Where: "/adrs/" + a.ID}
	}
	if b.d.ADRs == nil {
		b.d.ADRs = []ADR{}
	}
}

// contextOf returns the first section of an ADR's body that says why it was
// written, for the one-line summary in lists: "Context", else the first section.
func contextOf(body string) string {
	_, heads := splitSections(body)
	for _, h := range heads {
		if strings.HasPrefix(strings.ToLower(h.name), "context") {
			return h.text
		}
	}
	if len(heads) > 0 {
		return heads[0].text
	}
	return body
}

type section struct{ name, text string }

func splitSections(body string) (before string, out []section) {
	var pre []string
	for _, line := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			out = append(out, section{name: strings.TrimSpace(line[3:])})
		case len(out) == 0:
			pre = append(pre, line)
		default:
			out[len(out)-1].text += line + "\n"
		}
	}
	return strings.Join(pre, "\n"), out
}

func (b *builder) work() {
	b.d.Work = []WorkItem{}
	for _, w := range b.p.Work {
		st := b.res.Work[w.ID]
		out := WorkItem{ID: w.ID, Title: w.Title, Status: w.Status, File: w.File, Blocked: st.Blocked, Problem: !st.OK,
			Context: w.Context, ReadyBy: w.ReadyBy, ReadyOn: w.ReadyOn,
			Goal: markdown.Render(w.Goal), DoneWhen: markdown.Render(w.DoneWhen), OutOfScope: markdown.Render(w.OutOfScope), Log: markdown.Render(w.Log),
			Summary: firstSentence(markdown.PlainText(w.Goal))}
		for _, id := range w.Needs {
			need := WorkNeed{ID: id, Effective: "missing", Waiting: true}
			if ds, ok := b.res.Decisions[id]; ok {
				need.Effective = ds.Effective
				need.Waiting = ds.Effective != project.StatusDecided && ds.Effective != project.StatusNoted
			}
			out.Needs = append(out.Needs, need)
			for i := range b.d.Decisions {
				if b.d.Decisions[i].ID == id {
					b.d.Decisions[i].Work = append(b.d.Decisions[i].Work, w.ID)
				}
			}
		}
		for _, r := range w.Covers {
			out.Covers = append(out.Covers, string(r))
		}
		b.d.Work = append(b.d.Work, out)
	}
}

func (b *builder) docs() {
	for _, d := range b.p.Docs {
		out := Doc{Slug: d.Slug, Title: d.Title, Summary: d.Summary, File: d.File, HTML: markdown.Render(d.Body), Headings: markdown.Headings(d.Body)}
		for _, r := range d.Refs {
			out.Covers = append(out.Covers, string(r))
		}
		subject := ref.DocOf(d.Slug)
		out.Stale = b.staleReasons(subject)
		b.d.Docs = append(b.d.Docs, out)
		b.d.Elements[string(subject)] = &Element{Kind: "doc", Label: d.Title, Where: "/guide/" + d.Slug}
	}
	if b.d.Docs == nil {
		b.d.Docs = []Doc{}
	}
}

// connections fills in, for every element, the decisions and pages about it and
// what it depends on.
func (b *builder) connections() {
	refs := make([]ref.Ref, 0, len(b.d.Elements))
	for k := range b.d.Elements {
		refs = append(refs, ref.Ref(k))
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i] < refs[j] })
	for _, d := range b.p.Decisions {
		impact := d.Impact()
		for _, r := range refs {
			if !r.IsElement() {
				continue
			}
			for _, t := range impact {
				if t.IsElement() && ref.Related(t, r) {
					e := b.d.Elements[string(r)]
					e.Decisions = append(e.Decisions, d.ID)
					break
				}
			}
		}
	}
	for _, doc := range b.p.Docs {
		for _, r := range refs {
			if !r.IsElement() {
				continue
			}
			for _, t := range doc.Refs {
				if t == r || r.Within(t) {
					e := b.d.Elements[string(r)]
					e.Docs = append(e.Docs, doc.Slug)
					break
				}
			}
		}
	}
	for _, s := range refs {
		e := b.d.Elements[string(s)]
		for _, dep := range b.res.Deps[s] {
			e.DependsOn = append(e.DependsOn, Dep{Ref: string(dep.On), Why: dep.Why, Changed: dep.Changed})
			if other, ok := b.d.Elements[string(dep.On)]; ok && s.IsElement() {
				other.NeededBy = append(other.NeededBy, string(s))
			}
		}
		if s.IsElement() {
			e.Stale = b.staleReasons(s)
			e.Unaccounted = b.res.Unaccounted[s]
		}
	}
}

func humanize(id string) string {
	return strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(id))
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for i := 0; i < len(s)-1; i++ {
		if (s[i] == '.' || s[i] == '?' || s[i] == '!') && s[i+1] == ' ' && i > 40 {
			return s[:i+1]
		}
	}
	return s
}
