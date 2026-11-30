package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/signal"
	"os/user"
	"sort"
	"strings"
	"syscall"
	"time"

	"gitlab.com/boozt/insights/accord/internal/project"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

func cmdSnapshot(e *env, args []string) error {
	fs := flags(e, "snapshot")
	check := fs.Bool("check", false, "write nothing: exit 1 when the snapshot on disk is not what the code gives now")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	changed, file, err := project.Snapshot(ctx, root, *check)
	if err != nil {
		return err
	}
	switch {
	case *check && changed:
		fmt.Fprintf(e.stdout, "%s: source: the data model snapshot is not what the code gives now\n    fix: Run `accord snapshot`, then `accord check`, and commit the result with the change.\n", file)
		return errFailed
	case changed:
		fmt.Fprintf(e.stdout, "Wrote %s. Run `accord check` to see what the change needs.\n", file)
	default:
		fmt.Fprintf(e.stdout, "%s is up to date.\n", file)
	}
	return nil
}

func cmdSync(e *env, args []string) error {
	if _, err := parse(flags(e, "sync"), args); err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	recorded, _, res, err := project.Sync(root)
	if err != nil {
		return err
	}
	if len(recorded) == 0 {
		fmt.Fprintln(e.stdout, "accord.lock is up to date.")
	} else {
		fmt.Fprintf(e.stdout, "Recorded in %s: %s.\n", project.LockFile, strings.Join(recorded, ", "))
	}
	if errs, _ := tally(res.Findings); errs > 0 {
		fmt.Fprintf(e.stdout, "%s left that a sync cannot settle. Run `accord check`.\n", plural(errs, "problem is", "problems are"))
	}
	return nil
}

func cmdCheck(e *env, args []string) error {
	fs := flags(e, "check")
	asJSON := fs.Bool("json", false, "print the findings as JSON")
	base := fs.String("base", "", "also compare with this commit, normally the main branch: what was settled there is unchanged, and whoever decided here is the decider. For CI")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	if *base != "" {
		more, err := p.CheckBase(*base)
		if err != nil {
			return err
		}
		for _, f := range more {
			dup := false
			for _, have := range res.Findings {
				if have.Rule == f.Rule && ((f.File != "" && have.File == f.File) || (f.File == "" && have.Subject == f.Subject)) {
					dup = true
				}
			}
			if !dup {
				res.Findings = append(res.Findings, f)
			}
		}
	}
	errs, warns := tally(res.Findings)
	if *asJSON {
		out := struct {
			OK       bool              `json:"ok"`
			Errors   int               `json:"errors"`
			Warnings int               `json:"warnings"`
			Findings []project.Finding `json:"findings"`
		}{errs == 0, errs, warns, res.Findings}
		if out.Findings == nil {
			out.Findings = []project.Finding{}
		}
		enc := json.NewEncoder(e.stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		printFindings(e.stdout, res.Findings)
		switch {
		case errs > 0:
			if len(res.Findings) > 0 {
				fmt.Fprintln(e.stdout)
			}
			line := "accord: " + plural(errs, "problem", "problems")
			if warns > 0 {
				line += ", " + plural(warns, "warning", "warnings")
			}
			fmt.Fprintln(e.stdout, line+". Fix them in the order given: the first often causes the rest.")
		default:
			fmt.Fprintf(e.stdout, "accord: ok. %s: %s.\n", p.Config.Project, overview(p, res))
		}
	}
	if errs > 0 {
		return errFailed
	}
	return nil
}

// statusJSON is `accord status --json`: the same as the text, for a program.
type statusJSON struct {
	Project     string            `json:"project"`
	Summary     string            `json:"summary"`
	Waiting     []waitingJSON     `json:"waiting"`
	Planned     []plannedJSON     `json:"planned"`
	Stale       []staleJSON       `json:"stale"`
	Unaccounted []unaccountedJSON `json:"unaccounted"`
	Work        workStatusJSON    `json:"work"`
	Problems    int               `json:"problems"`
}

type waitingJSON struct {
	ID       string `json:"id"` // a decision number, or adr:NNNN
	Title    string `json:"title"`
	For      string `json:"for"`
	Raised   string `json:"raised"`
	RaisedBy string `json:"raisedBy,omitempty"`
	File     string `json:"file"`
	Stale    bool   `json:"stale,omitempty"`
}

type plannedJSON struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Built int      `json:"built"`
	Total int      `json:"total"`
	ToDo  []string `json:"toDo"`
}

type staleJSON struct {
	Subject string   `json:"subject"`
	Because []string `json:"because"`
}

type unaccountedJSON struct {
	Ref     string   `json:"ref"`
	Changes []string `json:"changes"`
}

type workStatusJSON struct {
	Counts  map[string]int `json:"counts"`  // by state
	Blocked []workJSON     `json:"blocked"` // ready or doing, waiting for a decision
	Review  []workJSON     `json:"review"`  // waiting for a person to accept
	Drafts  []workJSON     `json:"drafts"`  // waiting for a person to make them ready
}

func cmdStatus(e *env, args []string) error {
	fs := flags(e, "status")
	asJSON := fs.Bool("json", false, "print the status as JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	st := statusJSON{Project: p.Config.Project, Summary: overview(p, res), Waiting: []waitingJSON{}, Planned: []plannedJSON{}, Stale: []staleJSON{}, Unaccounted: []unaccountedJSON{},
		Work: workStatusJSON{Counts: map[string]int{}, Blocked: []workJSON{}, Review: []workJSON{}, Drafts: []workJSON{}}}
	for _, d := range p.Decisions {
		ds := res.Decisions[d.ID]
		switch {
		case d.Status == project.StatusOpen:
			st.Waiting = append(st.Waiting, waitingJSON{ID: d.ID, Title: d.Title, For: d.Decider, Raised: d.Raised, RaisedBy: d.RaisedBy, File: d.File, Stale: ds.Stale})
		case ds.Phase == project.PhasePlanned:
			pl := plannedJSON{ID: d.ID, Title: d.Title, Built: ds.Landed, Total: len(ds.Changes), ToDo: []string{}}
			for _, c := range ds.Changes {
				if !c.Landed {
					pl.ToDo = append(pl.ToDo, c.Op.Key())
				}
			}
			st.Planned = append(st.Planned, pl)
		}
	}
	for _, a := range p.ADRs {
		if a.Status == project.ADRProposed {
			who := strings.Join(a.Deciders, " or ")
			if who == "" {
				who = "nobody yet"
			}
			st.Waiting = append(st.Waiting, waitingJSON{ID: "adr:" + a.ID, Title: a.Title, For: who, Raised: a.Date, File: a.File})
		}
	}
	for _, s := range sortedRefs(res.Stale) {
		var what []string
		for _, d := range res.Stale[s] {
			what = append(what, string(d.On))
		}
		st.Stale = append(st.Stale, staleJSON{Subject: string(s), Because: what})
	}
	for _, r := range sortedRefs(res.Unaccounted) {
		st.Unaccounted = append(st.Unaccounted, unaccountedJSON{Ref: string(r), Changes: res.Unaccounted[r]})
	}
	for _, w := range p.Work {
		st.Work.Counts[w.Status]++
		item := workItem(p, res, w, false)
		switch {
		case res.Work[w.ID].Blocked:
			st.Work.Blocked = append(st.Work.Blocked, item)
		case w.Status == project.WorkReview:
			st.Work.Review = append(st.Work.Review, item)
		case w.Status == project.WorkDraft:
			st.Work.Drafts = append(st.Work.Drafts, item)
		}
	}
	st.Problems, _ = tally(res.Findings)
	if *asJSON {
		return printJSON(e.stdout, st)
	}

	w := e.stdout
	fmt.Fprintf(w, "%s: %s\n", st.Project, st.Summary)
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(w, "\n%s\n", title)
		for _, l := range lines {
			fmt.Fprintln(w, "  "+l)
		}
	}
	var waiting, planned []string
	for _, x := range st.Waiting {
		if strings.HasPrefix(x.ID, "adr:") {
			waiting = append(waiting, fmt.Sprintf("%s  %s\n        for %s, proposed %s\n        %s", x.ID, x.Title, x.For, x.Raised, x.File))
			continue
		}
		note := ""
		if x.Stale {
			note = "  (must be confirmed again before it can be decided)"
		}
		waiting = append(waiting, fmt.Sprintf("%s  %s\n        for %s, raised %s by %s%s\n        %s", x.ID, x.Title, x.For, x.Raised, x.RaisedBy, note, x.File))
	}
	for _, x := range st.Planned {
		planned = append(planned, fmt.Sprintf("%s  %s\n        %d of %s built", x.ID, x.Title, x.Built, plural(x.Total, "change", "changes")))
		for _, c := range x.ToDo {
			planned = append(planned, "        to do: "+c)
		}
	}
	section("Waiting for a decision", waiting)
	section("Decided, not built yet", planned)
	var stale []string
	for _, x := range st.Stale {
		stale = append(stale, fmt.Sprintf("%s  because of %s", x.Subject, strings.Join(x.Because, ", ")))
	}
	section("To look at again", stale)
	var loose []string
	for _, x := range st.Unaccounted {
		loose = append(loose, fmt.Sprintf("%s %s", x.Ref, strings.Join(x.Changes, "; ")))
	}
	section("Changed without a decision or a notice", loose)

	if len(p.Work) > 0 {
		var counts []string
		for _, s := range project.WorkStates {
			if n := st.Work.Counts[s]; n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", n, s))
			}
		}
		lines := []string{strings.Join(counts, ", ")}
		for _, x := range st.Work.Blocked {
			wi, _ := p.WorkItem(x.ID)
			lines = append(lines, fmt.Sprintf("%s  %s\n        blocked: waits for %s", x.ID, x.Title, p.WaitingFor(res, wi)))
		}
		section("Work", lines)
		var person []string
		for _, x := range st.Work.Review {
			person = append(person, fmt.Sprintf("%s  %s\n        in review: a person accepts it with `accord work done %s`", x.ID, x.Title, x.ID))
		}
		for _, x := range st.Work.Drafts {
			person = append(person, fmt.Sprintf("%s  %s\n        a draft: a person makes it ready with `accord ready %s`", x.ID, x.Title, x.ID))
		}
		section("Work waiting for a person", person)
	}

	fmt.Fprintln(w)
	if st.Problems > 0 {
		fmt.Fprintf(w, "check: %s. Run `accord check` for each one and its fix.\n", plural(st.Problems, "problem", "problems"))
	} else {
		fmt.Fprintln(w, "check: ok")
	}
	return nil
}

func sortedRefs[V any](m map[ref.Ref]V) []ref.Ref {
	keys := make([]ref.Ref, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func cmdShow(e *env, args []string) error {
	pos, err := parse(flags(e, "show"), args)
	if err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	res := p.Evaluate()
	w := e.stdout
	if len(pos) == 0 || !strings.Contains(pos[0], ":") {
		kind := ""
		if len(pos) > 0 {
			kind = pos[0]
		}
		n := 0
		for _, r := range p.Current.Refs() {
			if kind == "" || string(r.Kind()) == kind {
				fmt.Fprintln(w, r)
				n++
			}
		}
		if kind == "" || kind == string(ref.Doc) {
			for _, d := range p.Docs {
				fmt.Fprintf(w, "%s  %s\n", ref.DocOf(d.Slug), d.Title)
				n++
			}
		}
		if kind == "" || kind == string(ref.Decision) {
			for _, d := range p.Decisions {
				fmt.Fprintf(w, "%s  %s  [%s]\n", ref.DecisionOf(d.ID), d.Title, res.Decisions[d.ID].Effective)
				n++
			}
		}
		if n == 0 && kind != "" {
			return fmt.Errorf("nothing of kind %q. The kinds are entity, field, chart, state, transition, endpoint, doc and decision", kind)
		}
		return nil
	}
	r, err := ref.Parse(strings.Join(pos, " "))
	if err != nil {
		return err
	}
	switch r.Kind() {
	case ref.Decision:
		d, ok := p.Decision(r.Path())
		if !ok {
			return fmt.Errorf("there is no %s", r)
		}
		st := res.Decisions[d.ID]
		fmt.Fprintf(w, "%s  %s\n  %s, %s", r, d.Title, d.Class, st.Effective)
		if st.SupersededBy != "" {
			fmt.Fprintf(w, " by %s", st.SupersededBy)
		}
		if d.Decided != "" {
			fmt.Fprintf(w, ": option %s, by %s on %s", d.Decided, d.DecidedBy, d.DecidedOn)
		}
		fmt.Fprintf(w, "\n  %s\n", d.File)
		for _, o := range d.Options {
			mark := " "
			if o.ID == d.Recommended {
				mark = "*"
			}
			fmt.Fprintf(w, "  %s option %s: %s\n", mark, o.ID, o.Title)
			for _, op := range o.Ops {
				fmt.Fprintf(w, "        %s\n", op.Key())
			}
		}
		for _, c := range st.Changes {
			state := "to do"
			if c.Landed {
				state = "built"
			}
			fmt.Fprintf(w, "  %-6s %s\n", state, c.Op.Key())
		}
	case ref.Doc:
		d, ok := p.Doc(r.Path())
		if !ok {
			return fmt.Errorf("there is no %s", r)
		}
		fmt.Fprintf(w, "%s  %s\n  %s\n", r, d.Title, d.File)
	default:
		attrs, ok := p.Current.Attrs(r)
		if !ok {
			return fmt.Errorf("there is no %s. `accord show %s` lists what exists", r, r.Kind())
		}
		fmt.Fprintln(w, r)
		for _, k := range sortedKeys(attrs) {
			fmt.Fprintf(w, "  %s: %s\n", k, attrs[k])
		}
		for _, c := range p.Current.Children(r) {
			fmt.Fprintf(w, "  contains %s\n", c)
		}
		for _, d := range p.Decisions {
			for _, t := range d.Impact() {
				if ref.Related(t, r) {
					fmt.Fprintf(w, "  decision %s (%s): %s\n", d.ID, res.Decisions[d.ID].Effective, d.Title)
					break
				}
			}
		}
		for _, d := range p.Docs {
			for _, t := range d.Refs {
				if ref.Related(t, r) {
					fmt.Fprintf(w, "  described in %s: %s\n", ref.DocOf(d.Slug), d.Title)
					break
				}
			}
		}
	}
	if deps := res.Deps[r]; len(deps) > 0 {
		fmt.Fprintln(w, "  depends on:")
		for _, d := range deps {
			note := ""
			if d.Changed {
				note = "  (changed since it was last confirmed)"
			}
			fmt.Fprintf(w, "    %s%s\n", d.On, note)
		}
	}
	return nil
}

func cmdRaise(e *env, args []string) error {
	fs := flags(e, "raise")
	notice := fs.Bool("notice", false, "log a change an agent may make on its own, instead of asking a person")
	by := fs.String("by", "", "who raises it (default: the agent, or your user name)")
	decider := fs.String("decider", "", "who decides (default: the first decider in accord/accord.json)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	if *by == "" {
		*by = defaultAuthor(e)
	}
	file, err := project.Raise(root, project.RaiseInput{Title: strings.Join(pos, " "), Notice: *notice, By: *by, Decider: *decider, On: time.Now()})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Created %s\n", file)
	if *notice {
		fmt.Fprintln(e.stdout, "Fill in what changed and why, list the changes in the accord block, then run `accord sync` and `accord check`.")
	} else {
		fmt.Fprintln(e.stdout, "Fill in the question, the options with what each changes, and your recommendation. Then run `accord sync` and `accord check`.")
		fmt.Fprintln(e.stdout, "Nothing an option changes may be built before the decider has chosen.")
	}
	return nil
}

func defaultAuthor(e *env) string {
	if a := agentEnv(e.getenv); a != "" {
		return "agent"
	}
	if u, err := user.Current(); err == nil {
		if u.Name != "" {
			return u.Name
		}
		return u.Username
	}
	return "unknown"
}

// agentEnv returns the name of an environment variable that shows a coding
// agent is running this command, or "" when it looks like a person.
//
// This is one layer of several, and the weakest: an agent that wants to can
// unset a variable. The agent's instructions come first, the hook stops the
// command before it runs, and `accord check --base` in CI is the layer that
// cannot be talked around, because it looks at who authored the commit.
func agentEnv(getenv func(string) string) string {
	for _, k := range []string{"ACCORD_AGENT", "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "GEMINI_CLI", "CODEX_SANDBOX", "CURSOR_AGENT"} {
		if v := getenv(k); v != "" && v != "0" && v != "false" {
			return k
		}
	}
	return ""
}

// person makes sure a person is at the keyboard for a write that only a person may make.
func person(e *env, action string) error {
	if k := agentEnv(e.getenv); k != "" {
		return fmt.Errorf("%s is a person's to do, and this is an agent's session (%s is set).\nTell the decider what is waiting and stop there: `accord status` lists it", action, k)
	}
	if !e.isTTY {
		return fmt.Errorf("%s needs a person at a terminal. Run it yourself, or use the interface: `accord serve`", action)
	}
	return nil
}

func cmdDecide(e *env, args []string) error {
	fs := flags(e, "decide")
	by := fs.String("by", "", "your name, as it is listed under deciders")
	note := fs.String("note", "", "a sentence for the record: why, or under which condition")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		fs.Usage()
		return errFailed
	}
	if err := person(e, "Deciding"); err != nil {
		return err
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	if strings.HasPrefix(pos[0], "adr:") {
		return decideADR(e, p, strings.TrimPrefix(pos[0], "adr:"), pos[1], *by, *note)
	}
	id := strings.TrimPrefix(pos[0], "decision:")
	d, ok := p.Decision(id)
	if !ok {
		return fmt.Errorf("there is no decision %s", id)
	}
	if *by == "" {
		*by = d.Decider
	}
	opt, ok := d.Option(pos[1])
	if !ok {
		return fmt.Errorf("decision %s has no option %q", id, pos[1])
	}
	fmt.Fprintf(e.stdout, "Decision %s: %s\nYou choose option %s: %s\n", d.ID, d.Title, opt.ID, opt.Title)
	for _, op := range opt.Ops {
		fmt.Fprintf(e.stdout, "  it will %s\n", op.Key())
	}
	fmt.Fprintf(e.stdout, "This is recorded as decided by %s and cannot be edited afterwards, only superseded.\nType the number of the decision to confirm: ", *by)
	line, _ := bufio.NewReader(e.stdin).ReadString('\n')
	if strings.TrimSpace(line) != d.ID {
		return errors.New("not confirmed: nothing was written")
	}
	out, err := project.Decide(p.Root, project.DecideInput{ID: id, Option: opt.ID, By: *by, Note: *note, On: time.Now()})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Decided. %s and %s are changed: commit them.\n", out.File, project.LockFile)
	return nil
}

// decideADR is `accord decide adr:NNNN accept|reject`, for a person at a terminal.
func decideADR(e *env, p *project.Project, id, outcome, by, note string) error {
	a, ok := p.ADR(id)
	if !ok {
		return fmt.Errorf("there is no ADR %s", id)
	}
	if by == "" {
		if len(a.Deciders) != 1 {
			return fmt.Errorf("ADR %s names %d deciders: say which one you are with --by", a.ID, len(a.Deciders))
		}
		by = a.Deciders[0]
	}
	verb := map[string]string{"accept": "accept", "accepted": "accept", "reject": "reject", "rejected": "reject"}[strings.ToLower(outcome)]
	if verb == "" {
		return fmt.Errorf("an ADR is accepted or rejected: `accord decide adr:%s accept` or `accord decide adr:%s reject`", a.ID, a.ID)
	}
	fmt.Fprintf(e.stdout, "ADR %s: %s\nYou %s it.\n", a.ID, a.Title, verb)
	fmt.Fprintf(e.stdout, "This is recorded as decided by %s and cannot be edited afterwards, only superseded by a later ADR.\nType the number of the ADR to confirm: ", by)
	line, _ := bufio.NewReader(e.stdin).ReadString('\n')
	if strings.TrimSpace(line) != a.ID {
		return errors.New("not confirmed: nothing was written")
	}
	file, err := project.DecideADR(p.Root, project.DecideInput{ID: a.ID, Option: verb, By: by, Note: note, On: time.Now()})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Decided. %s and %s are changed: commit them.\n", file, project.LockFile)
	return nil
}

func cmdWithdraw(e *env, args []string) error {
	fs := flags(e, "withdraw")
	reason := fs.String("reason", "", "why the question no longer needs an answer")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return errFailed
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	d, err := project.Withdraw(root, strings.TrimPrefix(pos[0], "decision:"), *reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Withdrawn: %s\n", d.File)
	return nil
}

func cmdConfirm(e *env, args []string) error {
	pos, err := parse(flags(e, "confirm"), args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New("name what you looked at again, such as `accord confirm doc:borrowing-a-tool`. `accord status` lists what is waiting")
	}
	// A reference to an endpoint contains a space: "endpoint:GET /loans".
	var subjects []string
	for _, a := range pos {
		if strings.HasPrefix(a, "/") && len(subjects) > 0 && strings.HasPrefix(subjects[len(subjects)-1], "endpoint:") {
			subjects[len(subjects)-1] += " " + a
			continue
		}
		subjects = append(subjects, a)
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	human := agentEnv(e.getenv) == "" && e.isTTY
	done, err := project.Confirm(root, subjects, human)
	if err != nil {
		return err
	}
	if len(done) == 0 {
		fmt.Fprintln(e.stdout, "Nothing to confirm: none of these is waiting to be looked at again.")
		return nil
	}
	for _, r := range done {
		fmt.Fprintf(e.stdout, "Confirmed %s\n", r)
	}
	return nil
}
