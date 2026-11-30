package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"gitlab.com/boozt/insights/accord/internal/project"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// The work items: what to build next, in the order a person agreed to. An agent
// reads the queue and moves an item through doing and review. A person makes it
// ready, and says when it is done or dropped.

// workJSON is one work item as the commands print it with --json.
type workJSON struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Status     string            `json:"status"`
	File       string            `json:"file"`
	Blocked    bool              `json:"blocked"`
	WaitingFor []needJSON        `json:"waitingFor,omitempty"` // the needed decisions that are not decided
	Needs      []needJSON        `json:"needs"`
	Covers     []string          `json:"covers"`
	Context    []string          `json:"context"`
	ReadyBy    string            `json:"readyBy,omitempty"`
	ReadyOn    string            `json:"readyOn,omitempty"`
	OK         bool              `json:"ok"` // no rule objects to it
	Goal       string            `json:"goal,omitempty"`
	DoneWhen   string            `json:"doneWhen,omitempty"`
	OutOfScope string            `json:"outOfScope,omitempty"`
	Log        string            `json:"log,omitempty"`
	Touches    []coverJSON       `json:"touches,omitempty"`
	Problems   []project.Finding `json:"problems,omitempty"`
}

type needJSON struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"` // open, decided, withdrawn, noted or superseded
	Decider string `json:"decider,omitempty"`
}

// coverJSON is what is known about one thing a work item covers.
type coverJSON struct {
	Ref       string   `json:"ref"`
	Exists    bool     `json:"exists"`
	Pending   []string `json:"pending,omitempty"`   // "planned in decision 0002", "drafted in decision 0004"
	Decisions []string `json:"decisions,omitempty"` // every decision about it, with its state
	Docs      []string `json:"docs,omitempty"`      // the pages that describe it
}

func workItem(p *project.Project, res *project.Result, w *project.WorkItem, detail bool) workJSON {
	st := res.Work[w.ID]
	out := workJSON{ID: w.ID, Title: w.Title, Status: w.Status, File: w.File, Blocked: st.Blocked, ReadyBy: w.ReadyBy, ReadyOn: w.ReadyOn, OK: st.OK,
		Needs: []needJSON{}, Covers: []string{}, Context: append([]string{}, w.Context...)}
	for _, id := range w.Needs {
		n := needJSON{ID: id, Status: "missing"}
		if d, ok := p.Decision(id); ok {
			n = needJSON{ID: id, Title: d.Title, Status: res.Decisions[id].Effective, Decider: d.Decider}
		}
		out.Needs = append(out.Needs, n)
		for _, wid := range st.Waiting {
			if wid == id {
				out.WaitingFor = append(out.WaitingFor, n)
			}
		}
	}
	for _, r := range w.Covers {
		out.Covers = append(out.Covers, string(r))
	}
	if !detail {
		return out
	}
	out.Goal, out.DoneWhen, out.OutOfScope, out.Log = w.Goal, w.DoneWhen, w.OutOfScope, w.Log
	for _, r := range w.Covers {
		out.Touches = append(out.Touches, cover(p, res, r))
	}
	for _, f := range res.Findings {
		if f.File == w.File {
			out.Problems = append(out.Problems, f)
		}
	}
	return out
}

// cover says what `accord show` knows about a reference.
func cover(p *project.Project, res *project.Result, r ref.Ref) coverJSON {
	c := coverJSON{Ref: string(r)}
	switch r.Kind() {
	case ref.Doc:
		_, c.Exists = p.Doc(r.Path())
	case ref.ADR:
		_, c.Exists = p.ADR(r.Path())
	default:
		c.Exists = p.Current.Has(r)
	}
	for _, d := range p.Decisions {
		st := res.Decisions[d.ID]
		if d.Class == project.ClassDecide && d.Status == project.StatusOpen {
			for _, o := range d.Options {
				for _, op := range o.Ops {
					if op.Ref == r {
						c.Pending = append(c.Pending, fmt.Sprintf("%s in decision %s, option %s (open)", op.Kind, d.ID, o.ID))
					}
				}
			}
		} else {
			for _, ch := range st.Changes {
				if ch.Op.Ref == r && !ch.Landed && st.SupersededBy == "" {
					c.Pending = append(c.Pending, fmt.Sprintf("%s in decision %s (planned)", ch.Op.Kind, d.ID))
				}
			}
		}
		if r.IsElement() {
			for _, t := range d.Impact() {
				if t.IsElement() && ref.Related(t, r) {
					c.Decisions = append(c.Decisions, fmt.Sprintf("%s %s (%s)", d.ID, d.Title, st.Effective))
					break
				}
			}
		}
	}
	for _, d := range p.Docs {
		for _, t := range d.Refs {
			if r.IsElement() && ref.Related(t, r) {
				c.Docs = append(c.Docs, fmt.Sprintf("%s %s", ref.DocOf(d.Slug), d.Title))
				break
			}
		}
	}
	return c
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdWork(e *env, args []string) error {
	sub := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "":
		return workList(e, args)
	case "next":
		return workNext(e, args)
	case "show":
		return workShow(e, args)
	case "new":
		return workNew(e, args)
	case "start":
		return workMove(e, args, project.WorkDoing)
	case "review":
		return workMove(e, args, project.WorkReview)
	case "done":
		return workClose(e, args, project.WorkDone)
	case "drop":
		return workClose(e, args, project.WorkDropped)
	}
	return fmt.Errorf("there is no `accord work %s`. The subcommands are next, show, new, start, review, done and drop", sub)
}

func workList(e *env, args []string) error {
	fs := flags(e, "work")
	asJSON := fs.Bool("json", false, "print the items as JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	if *asJSON {
		out := []workJSON{}
		for _, w := range p.Work {
			out = append(out, workItem(p, res, w, false))
		}
		return printJSON(e.stdout, out)
	}
	if len(p.Work) == 0 {
		fmt.Fprintln(e.stdout, "There are no work items. `accord work new \"title\"` starts one.")
		return nil
	}
	for i, status := range project.WorkStates {
		var lines []string
		for _, w := range p.Work {
			if w.Status != status {
				continue
			}
			line := fmt.Sprintf("  %s  %s", w.ID, w.Title)
			if res.Work[w.ID].Blocked {
				line += "\n        blocked: waits for " + p.WaitingFor(res, w)
			}
			if !res.Work[w.ID].OK {
				line += "\n        a rule objects to it: `accord work show " + w.ID + "`"
			}
			lines = append(lines, line)
		}
		if len(lines) == 0 {
			continue
		}
		if i > 0 {
			fmt.Fprintln(e.stdout)
		}
		fmt.Fprintf(e.stdout, "%s\n%s\n", upperFirst(status), strings.Join(lines, "\n"))
	}
	return nil
}

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func workNext(e *env, args []string) error {
	fs := flags(e, "work")
	asJSON := fs.Bool("json", false, "print the item as JSON, or {} when nothing is ready")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	w := p.NextWork(res)
	if *asJSON {
		if w == nil {
			fmt.Fprintln(e.stdout, "{}")
			return nil
		}
		return printJSON(e.stdout, workItem(p, res, w, true))
	}
	if w == nil {
		fmt.Fprintln(e.stdout, "Nothing is ready to build.")
		for _, x := range p.Work {
			st := res.Work[x.ID]
			switch {
			case st.Blocked:
				fmt.Fprintf(e.stdout, "  %s %s is %s and waits for %s\n", x.ID, x.Title, x.Status, p.WaitingFor(res, x))
			case (x.Status == project.WorkReady || x.Status == project.WorkDoing) && !st.OK:
				fmt.Fprintf(e.stdout, "  %s %s is %s, and a rule objects to it: `accord work show %s`\n", x.ID, x.Title, x.Status, x.ID)
			case x.Status == project.WorkReview:
				fmt.Fprintf(e.stdout, "  %s %s is in review, waiting for a person\n", x.ID, x.Title)
			case x.Status == project.WorkDraft:
				fmt.Fprintf(e.stdout, "  %s %s is a draft, waiting for a person to make it ready\n", x.ID, x.Title)
			}
		}
		return nil
	}
	if w.Status == project.WorkDoing {
		fmt.Fprintf(e.stdout, "Being built: %s %s\n  %s\nFinish it first. Then `accord work review %s`.\n", w.ID, w.Title, w.File, w.ID)
	} else {
		fmt.Fprintf(e.stdout, "Next: %s %s\n  %s\nRead it (`accord work show %s`), then `accord work start %s`.\n", w.ID, w.Title, w.File, w.ID, w.ID)
	}
	return nil
}

func workShow(e *env, args []string) error {
	fs := flags(e, "work")
	asJSON := fs.Bool("json", false, "print the item as JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("name the item: accord work show NNNN")
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	w, ok := p.WorkItem(strings.TrimPrefix(pos[0], "work:"))
	if !ok {
		return fmt.Errorf("there is no work item %s. `accord work` lists them", pos[0])
	}
	item := workItem(p, res, w, true)
	if *asJSON {
		return printJSON(e.stdout, item)
	}
	out := e.stdout
	fmt.Fprintf(out, "%s  %s\n  %s", w.ID, w.Title, w.Status)
	if w.ReadyBy != "" {
		fmt.Fprintf(out, ", made ready by %s on %s", w.ReadyBy, w.ReadyOn)
	}
	if item.Blocked {
		fmt.Fprintf(out, ". Blocked: waits for %s", p.WaitingFor(res, w))
	}
	fmt.Fprintf(out, "\n  %s\n", w.File)
	if len(item.Needs) > 0 {
		fmt.Fprintln(out, "\nNeeds")
		for _, n := range item.Needs {
			line := fmt.Sprintf("  decision %s %s: %s", n.ID, n.Title, n.Status)
			if n.Status == project.StatusOpen {
				line += ", for " + n.Decider
			}
			fmt.Fprintln(out, line)
		}
	}
	if len(item.Touches) > 0 {
		fmt.Fprintln(out, "\nCovers")
		for _, c := range item.Touches {
			state := "exists"
			if !c.Exists {
				state = "not there yet"
			}
			fmt.Fprintf(out, "  %s (%s)\n", c.Ref, state)
			for _, s := range c.Pending {
				fmt.Fprintf(out, "      %s\n", s)
			}
			for _, s := range c.Decisions {
				fmt.Fprintf(out, "      decision %s\n", s)
			}
			for _, s := range c.Docs {
				fmt.Fprintf(out, "      described in %s\n", s)
			}
		}
	}
	if len(w.Context) > 0 {
		fmt.Fprintln(out, "\nContext")
		for _, c := range w.Context {
			fmt.Fprintf(out, "  %s\n", c)
		}
	}
	for _, s := range []struct{ name, text string }{{"Goal", w.Goal}, {"Done when", w.DoneWhen}, {"Out of scope", w.OutOfScope}, {"Log", w.Log}} {
		if s.text != "" {
			fmt.Fprintf(out, "\n## %s\n\n%s\n", s.name, s.text)
		}
	}
	if len(item.Problems) > 0 {
		fmt.Fprintln(out)
		printFindings(out, item.Problems)
	}
	return nil
}

func workNew(e *env, args []string) error {
	pos, err := parse(flags(e, "work"), args)
	if err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	file, err := project.NewWork(root, strings.Join(pos, " "))
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Created %s, a draft.\n", file)
	fmt.Fprintln(e.stdout, "Fill in the goal, what done means and what is out of scope, then run `accord check`.")
	fmt.Fprintf(e.stdout, "A person makes it ready to build: `accord ready %s`.\n", path.Base(file)[:4])
	return nil
}

func workMove(e *env, args []string, to string) error {
	pos, err := parse(flags(e, "work"), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("name the item: accord work %s NNNN", map[string]string{project.WorkDoing: "start", project.WorkReview: "review"}[to])
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	w, err := project.MoveWork(root, pos[0], to, time.Now())
	if err != nil {
		return err
	}
	if to == project.WorkDoing {
		fmt.Fprintf(e.stdout, "Started %s: %s is doing.\nWhen every box under ## Done when is ticked, `accord work review %s`.\n", w.ID, w.File, w.ID)
	} else {
		fmt.Fprintf(e.stdout, "%s is in review, waiting for a person: `accord work done %s` accepts it.\n", w.File, w.ID)
	}
	return nil
}

// byWhom is the person behind --by: the name given, or the only decider there is.
func byWhom(p *project.Project, by string) (string, error) {
	if by != "" {
		return by, nil
	}
	if len(p.Config.Deciders) == 1 {
		return p.Config.Deciders[0].Name, nil
	}
	return "", fmt.Errorf("say who you are with --by: one of %s", p.Config.DeciderNames())
}

func workClose(e *env, args []string, to string) error {
	name := map[string]string{project.WorkDone: "done", project.WorkDropped: "drop"}[to]
	fs := flags(e, "work")
	by := fs.String("by", "", "your name, as it is listed under deciders")
	reason := fs.String("reason", "", "why it is dropped; for done, an optional sentence for the log")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("name the item: accord work %s NNNN", name)
	}
	if err := person(e, "Closing a work item"); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	who, err := byWhom(p, *by)
	if err != nil {
		return err
	}
	w, err := project.CloseWork(p.Root, to, project.WorkInput{ID: pos[0], By: who, Reason: *reason, On: time.Now()})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%s is %s. It and %s are changed: commit them.\n", w.File, w.Status, project.LockFile)
	return nil
}

func cmdReady(e *env, args []string) error {
	fs := flags(e, "ready")
	by := fs.String("by", "", "your name, as it is listed under deciders")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return errFailed
	}
	if err := person(e, "Making work ready"); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	who, err := byWhom(p, *by)
	if err != nil {
		return err
	}
	w, err := project.Ready(p.Root, project.WorkInput{ID: pos[0], By: who, On: time.Now()})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Ready: %s %s, by %s.\n%s and %s are changed: commit them.\n", w.ID, w.Title, w.ReadyBy, w.File, project.LockFile)
	return nil
}
