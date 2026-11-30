# accord

accord keeps a software project and the people it is built for in accord. It is
the link between the developers and coding agents on one side, and the project
managers, the business sponsor and the end users on the other.

It gives them one picture of the system, taken from the code:

- the **data model**, the **processes** (SCXML statecharts) and the **API**, as they
  are today, with what is **drafted** and what is **planned** drawn on top;
- the **decisions** an agent has raised and that wait for a named person;
- the **log** of what was decided, by whom, and what it changed;
- the **guide** for end users, which goes stale when what it describes changes;
- the **technical decisions** (the project's ADRs), signed off by a named person
  like any other decision, and shown apart from the stakeholders' log;
- the **work items**: what to build next, in order, each next to the decisions
  it builds from.

And it holds everyone to a few hard rules: the system changes only when a
decision or a notice accounts for it, only the named decider decides, a decided
decision is never edited, whatever depends on something that changed has to
be looked at again before the check passes, and only a person makes work ready
or calls it done.

It is a folder in the repository, a command that checks it, and instructions
that teach coding agents to keep it true. The interface is a rendering of the
repository and nothing else: it opens locally, or is hosted as static files.

accord keeps work items, and is not a tracker. A work item says what to build,
what done means and which decisions it needs. It has no assignee, priority,
estimate, due date, sprint or comment thread: its number is its place in the
queue. Anyone drafts one, a person makes it ready, a coding agent takes the next
ready one with `accord work next`, and a person says when it is done. An item
whose decision is still open is blocked until the decision is made. Planning,
reporting and everything else a tracker does stays in the project's tracker.

`accord` is a working name.

## Try it

```bash
make build                       # bin/accord. Needs Go, and nothing else
cd examples/toolshed             # a tool library's lending desk
../../bin/accord status          # what is waiting, and for whom
../../bin/accord check           # the gate
../../bin/accord serve --open    # the interface
```

The example has decisions in every state: two open, one decided and half built,
one built, one notice, one withdrawn. It has three work items: one done, one
ready and blocked on an open decision, one draft. It also has two technical
decisions in `docs/adr/`: one accepted, one waiting.

## In a project

```bash
accord init --project "Toolshed" --decider "Dana Whitfield, Programme lead" --adapter postgres
```

[docs/method.md](docs/method.md) is the method: the folder, the life of a
decision, the rules, how they are enforced, and how to set a project up.

| Command | What it does |
| --- | --- |
| `accord status` | What is waiting: open decisions, planned changes, things to look at again, work. `--json` |
| `accord show [reference]` | What exists and can be referred to, or everything about one thing |
| `accord class <change>` | What a change needs before it is made: nothing, a notice or a decision |
| `accord raise "question"` | Start a decision for a person. `--notice` logs a change an agent may make |
| `accord decide NNNN <option>` | Record the decider's choice. A person at a terminal only |
| `accord decide adr:NNNN accept` | Accept (or `reject`) a technical decision. Its decider only |
| `accord withdraw NNNN` | Close an open decision whose question went away |
| `accord confirm <reference>` | Record that something was looked at again |
| `accord work` | The work items by state, and which are blocked. `next`, `show NNNN`, `new "title"` |
| `accord work start NNNN` | Start building an item: ready to doing. `review NNNN` hands it back |
| `accord ready NNNN` | Make a work item ready to build. A person at a terminal only |
| `accord work done NNNN` | Accept a reviewed item. `drop NNNN --reason "..."` closes one unbuilt. A person only |
| `accord snapshot` | Write today's data model from the database |
| `accord sync` | Record in the lock what the rules allow |
| `accord check` | Apply every rule. `--base origin/main` adds what only history shows. This is the gate |
| `accord serve` | The interface, locally. Deciders can decide on the page |
| `accord build` | The interface as static files. `--single` for one file |
| `accord init` | Set a repository up, or bring its agent pack up to date |
| `accord rules` | Every rule, in a sentence |

## How it is built

Go, standard library only. One binary with the interface compiled in. No
dependencies to audit, no network at build time, no build step for the page.

| Path | What |
| --- | --- |
| `cmd/accord` | The commands, and the tests that drive them against the example |
| `internal/ref` | Typed references |
| `internal/model` | The neutral model, and the readers for the data model, SCXML and OpenAPI |
| `internal/project` | The folder, the rules, the lock, and the few writes |
| `internal/layout` | Layered graph layout for the drawings |
| `internal/markdown` | A small, safe Markdown renderer |
| `internal/site` | The data the page draws, the static build and the local server |
| `internal/scaffold` | `accord init`, the agent instructions and the hooks |
| `examples/toolshed` | The example, which is also the test fixture |
| `docs/` | The method, and the decisions behind accord itself |

`make check` is the definition of done.
