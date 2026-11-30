package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/project"
	"gitlab.com/boozt/insights/accord/internal/ref"
	"gitlab.com/boozt/insights/accord/internal/scaffold"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, "; ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func cmdInit(e *env, args []string) error {
	fs := flags(e, "init")
	name := fs.String("project", "", "the name stakeholders know the project by (default: the directory's name)")
	adapter := fs.String("adapter", "", "write a ready-made snapshot adapter: postgres")
	var deciders listFlag
	fs.Var(&deciders, "decider", "a person who decides, as \"Name\" or \"Name, Role\". Repeat for more")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	root, err := filepath.Abs(e.dir)
	if err != nil {
		return err
	}
	// Inside a repository that already has accord, init works on that one.
	if found, err := project.FindRoot(root); err == nil {
		root = found
	}
	report, err := scaffold.Init(root, scaffold.Options{Project: *name, Deciders: deciders, Adapter: *adapter})
	if err != nil {
		return err
	}
	for _, line := range report {
		fmt.Fprintln(e.stdout, line)
	}
	return nil
}

func cmdAdapter(e *env, args []string) error {
	pos, err := parse(flags(e, "adapter"), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("name the adapter: accord adapter postgres")
	}
	sql, err := scaffold.Adapter(pos[0])
	if err != nil {
		return err
	}
	_, err = e.stdout.Write(sql)
	return err
}

// cmdHook is what the agent's harness runs. It reads the hook's JSON on
// standard input. Exit 2 with a message on standard error blocks the tool call
// or sends the agent back to work: that is the harness's convention.
func cmdHook(e *env, args []string) error {
	input, err := io.ReadAll(io.LimitReader(e.stdin, 4<<20))
	if err != nil {
		return nil
	}
	dir := e.dir
	if d := e.getenv("CLAUDE_PROJECT_DIR"); d != "" && dir == "." {
		dir = d
	}
	root, err := project.FindRoot(dir)
	if err != nil {
		return nil // not an accord repository: nothing to guard
	}
	block, message := scaffold.Hook(root, input)
	if !block {
		return nil
	}
	fmt.Fprintln(e.stderr, message)
	return errBlocked
}

// errBlocked makes the process exit with status 2.
var errBlocked = errors.New("blocked")

// cmdClass answers the question an agent has before it changes something: may
// I, and what does it take?
func cmdClass(e *env, args []string) error {
	pos, err := parse(flags(e, "class"), args)
	if err != nil {
		return err
	}
	usage := errors.New("say what you want to change, such as:\n  accord class add field:lending.loan.extended_until\n  accord class change field:lending.loan.due_on description\n  accord class remove endpoint:DELETE /loans")
	if len(pos) < 2 {
		return usage
	}
	kind := project.OpKind(pos[0])
	if kind != project.Add && kind != project.Change && kind != project.Remove {
		return usage
	}
	rest := pos[1:]
	target := rest[0]
	rest = rest[1:]
	if strings.HasPrefix(target, "endpoint:") && len(rest) > 0 && strings.HasPrefix(rest[0], "/") {
		target += " " + rest[0]
		rest = rest[1:]
	}
	r, err := ref.Parse(target)
	if err != nil {
		return err
	}
	if !r.IsElement() {
		return fmt.Errorf("%s is not part of the data model, a statechart or the API. Pages and decisions are yours to write", r)
	}
	p, err := load(e)
	if err != nil {
		return err
	}
	w := e.stdout
	exists := p.Current.Has(r)
	switch {
	case kind == project.Add && exists:
		fmt.Fprintf(w, "Note: %s already exists. To alter it, ask about `change`.\n", r)
	case kind != project.Add && !exists:
		fmt.Fprintf(w, "Note: %s does not exist. `accord show %s` lists what does.\n", r, r.Kind())
	}
	class := ""
	switch kind {
	case project.Add:
		class = p.Config.Class(r.Kind(), "add")
	case project.Remove:
		class = p.Config.Class(r.Kind(), "remove")
	default:
		attrs := rest
		if len(attrs) == 0 {
			fmt.Fprintf(w, "A change to %s %s depends on what changes:\n", article(string(r.Kind())), r.Kind())
			for _, a := range model.Attributes[r.Kind()] {
				fmt.Fprintf(w, "  %-12s %s\n", a, p.Config.Class(r.Kind(), "change."+a))
			}
			fmt.Fprintln(w, "Name the attributes to get the answer for your change: accord class change", r, "<attribute>...")
			return nil
		}
		rank := map[string]int{project.ClassAutonomous: 0, project.ClassNotify: 1, project.ClassDecide: 2}
		class = project.ClassAutonomous
		for _, a := range attrs {
			if !model.HasAttribute(r.Kind(), a) {
				return fmt.Errorf("%s %s has no attribute %q. It has: %s", article(string(r.Kind())), r.Kind(), a, strings.Join(model.Attributes[r.Kind()], ", "))
			}
			if c := p.Config.Class(r.Kind(), "change."+a); rank[c] > rank[class] {
				class = c
			}
		}
	}
	fmt.Fprintf(w, "%s %s: %s\n", kind, r, class)
	switch class {
	case project.ClassAutonomous:
		fmt.Fprintln(w, "Make the change. No record is needed. Afterwards: `accord snapshot` if the database changed, `accord sync`, `accord check`.")
	case project.ClassNotify:
		fmt.Fprintln(w, "You may make the change, and you log it: `accord raise --notice \"<what changed>\"` with the change in its accord block. Then `accord sync` and `accord check`.")
	default:
		fmt.Fprintf(w, "A person has to choose first. Do not build it. Raise a decision (`accord raise \"<the question>\"`) with this change under the option it belongs to, and tell the user it is waiting. Deciders: %s.\n", p.Config.DeciderNames())
	}
	// What else would have to be looked at.
	res := p.Evaluate()
	var touched []string
	for subject, deps := range res.Deps {
		for _, d := range deps {
			if d.On == r || d.On.Within(r) || (!d.Own && r.Within(d.On)) {
				touched = append(touched, string(subject))
				break
			}
		}
	}
	sort.Strings(touched)
	if len(touched) > 0 {
		fmt.Fprintf(w, "When it changes, these have to be looked at again: %s.\n", strings.Join(touched, ", "))
	}
	return nil
}

func article(word string) string {
	if strings.ContainsAny(word[:1], "aeiou") {
		return "an"
	}
	return "a"
}
