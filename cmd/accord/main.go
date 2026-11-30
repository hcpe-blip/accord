// Command accord keeps a software project and the people it is built for in
// accord: one picture of what the system is and will become, and a record of
// the decisions that shape it. See docs/method.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/project"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

type command struct {
	name  string
	args  string
	short string
	run   func(env *env, args []string) error
}

// env is what a command gets to work with. Tests replace all of it.
type env struct {
	dir    string // where to look for the project
	stdout io.Writer
	stderr io.Writer
	stdin  io.Reader
	getenv func(string) string
	isTTY  bool
}

// errFailed means the command reported what is wrong itself: exit 1, print nothing more.
var errFailed = errors.New("failed")

var commands []command

func init() {
	commands = []command{
		{"init", "", "Set a repository up for accord: the folder, the config and the agent instructions", cmdInit},
		{"snapshot", "[--check]", "Write the current data model from the code, with the project's snapshot command", cmdSnapshot},
		{"sync", "", "Record in accord.lock what the rules allow: explained changes, landed changes, new dependencies", cmdSync},
		{"check", "[--json] [--base commit]", "Apply every rule. Exit 1 when one is broken. This is the gate", cmdCheck},
		{"status", "[--json]", "What is waiting: open decisions, planned changes, things to look at again, work", cmdStatus},
		{"show", "[reference | kind]", "List what exists and can be referred to, or everything known about one thing", cmdShow},
		{"class", "<add|change|remove> <reference> [attribute...]", "Say what a change needs before you make it: nothing, a notice or a decision", cmdClass},
		{"raise", "[--notice] \"title\"", "Start a decision for a person, or a notice of a change an agent may make", cmdRaise},
		{"decide", "<number> <option> | adr:<number> accept|reject", "Record the decider's choice on a decision or an ADR. For a person at a terminal only", cmdDecide},
		{"withdraw", "<number> --reason \"...\"", "Close an open decision whose question went away", cmdWithdraw},
		{"work", "[next | show <number> | new \"title\" | start <number> | review <number> | done <number> | drop <number> --reason \"...\"] [--json]", "The work items: what to build next, and moving one through doing and review. Done and drop are a person's", cmdWork},
		{"ready", "<number> [--by name]", "Make a work item ready to build. For a person at a terminal only", cmdReady},
		{"confirm", "<reference>...", "Record that something was looked at again after what it depends on changed", cmdConfirm},
		{"build", "[--out dir]", "Write the interface as a static site, for hosting", cmdBuild},
		{"serve", "[--addr host:port]", "Open the interface locally. It reloads when the repository changes", cmdServe},
		{"rules", "", "Print the rules that check applies", cmdRules},
		{"adapter", "postgres", "Print a ready-made snapshot query", cmdAdapter},
		{"hook", "<event>", "Run by the coding agent's hooks. Not for people", cmdHook},
		{"version", "", "Print the version", cmdVersion},
	}
}

func main() {
	e := &env{dir: ".", stdout: os.Stdout, stderr: os.Stderr, stdin: os.Stdin, getenv: os.Getenv, isTTY: isTerminal(os.Stdin)}
	os.Exit(run(e, os.Args[1:]))
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func run(e *env, args []string) int {
	for len(args) >= 2 && args[0] == "-C" {
		e.dir = args[1]
		args = args[2:]
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(e.stdout)
		return 0
	}
	for _, c := range commands {
		if c.name != args[0] {
			continue
		}
		err := c.run(e, args[1:])
		switch {
		case err == nil:
			return 0
		case errors.Is(err, errFailed):
			return 1
		case errors.Is(err, errBlocked):
			return 2
		case errors.Is(err, flag.ErrHelp):
			return 0
		default:
			fmt.Fprintln(e.stderr, "accord:", err)
			return 2
		}
	}
	fmt.Fprintf(e.stderr, "accord: there is no command %q. Run `accord help`.\n", args[0])
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "accord keeps a project and its stakeholders in accord: one picture of the system")
	fmt.Fprintln(w, "as it is, as drafted and as planned, and a record of the decisions behind it.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage: accord [-C dir] <command> [arguments]")
	fmt.Fprintln(w)
	for _, c := range commands {
		if c.name == "hook" {
			continue
		}
		fmt.Fprintf(w, "  %s\n      %s\n", strings.TrimSpace(c.name+" "+c.args), c.short)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "The method is in docs/method.md. `accord rules` lists what `accord check` enforces.")
}

// flags makes a flag set that prints its own usage for the command.
func flags(e *env, name string) *flag.FlagSet {
	fs := flag.NewFlagSet("accord "+name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.Usage = func() {
		for _, c := range commands {
			if c.name == name {
				fmt.Fprintf(e.stderr, "Usage: accord %s %s\n\n%s.\n", c.name, c.args, c.short)
			}
		}
		if n := countFlags(fs); n > 0 {
			fmt.Fprintln(e.stderr)
			fs.PrintDefaults()
		}
	}
	return fs
}

func countFlags(fs *flag.FlagSet) (n int) {
	fs.VisitAll(func(*flag.Flag) { n++ })
	return n
}

// parse reads flags that may come before or after the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func load(e *env) (*project.Project, error) {
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return nil, err
	}
	return project.Load(root)
}

func cmdVersion(e *env, _ []string) error {
	fmt.Fprintln(e.stdout, "accord", version)
	return nil
}

func cmdRules(e *env, _ []string) error {
	fmt.Fprintln(e.stdout, "The rules `accord check` applies. The name in front is what a finding is labelled with.")
	fmt.Fprintln(e.stdout)
	for _, r := range project.Rules {
		fmt.Fprintf(e.stdout, "%s\n    %s\n", r.Name, r.Says)
	}
	return nil
}

// printFindings writes findings the way compilers do, so that editors and
// agents can follow them: location, rule, message, then what to do about it.
func printFindings(w io.Writer, fs []project.Finding) {
	for _, f := range fs {
		label := ""
		if f.Severity == project.Warning {
			label = " (warning)"
		}
		loc := f.File
		if loc != "" && f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		if loc == "" {
			loc = f.Subject
		}
		fmt.Fprintf(w, "%s: %s%s: %s\n", loc, f.Rule, label, f.Message)
		if f.Fix != "" {
			fmt.Fprintf(w, "    fix: %s\n", f.Fix)
		}
	}
}

func tally(fs []project.Finding) (errs, warns int) {
	for _, f := range fs {
		if f.Severity == project.Error {
			errs++
		} else {
			warns++
		}
	}
	return
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// overview is the one-line description of a project in good standing.
func overview(p *project.Project, res *project.Result) string {
	open := 0
	for _, d := range p.Decisions {
		if d.Status == project.StatusOpen {
			open++
		}
	}
	parts := []string{
		plural(len(p.Model.Entities), "entity", "entities"),
		plural(len(p.Model.Charts), "statechart", "statecharts"),
		plural(len(p.Model.Endpoints), "endpoint", "endpoints"),
		fmt.Sprintf("%s (%d open)", plural(len(p.Decisions), "decision", "decisions"), open),
		plural(len(p.Docs), "page", "pages"),
	}
	if p.Config.ADRs != "" {
		proposed := 0
		for _, a := range p.ADRs {
			if a.Status == project.ADRProposed {
				proposed++
			}
		}
		parts = append(parts, fmt.Sprintf("%s (%d proposed)", plural(len(p.ADRs), "ADR", "ADRs"), proposed))
	}
	if len(p.Work) > 0 {
		ready := 0
		for _, w := range p.Work {
			if w.Status == project.WorkReady {
				ready++
			}
		}
		parts = append(parts, fmt.Sprintf("%s (%d ready)", plural(len(p.Work), "work item", "work items"), ready))
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
