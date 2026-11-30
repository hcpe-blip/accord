# AGENTS.md

`accord`: a folder convention, a command and an agent pack that keep a project
and its stakeholders looking at the same system. `README.md` is the human guide.
`docs/method.md` is the method the tool implements: read it before changing a
rule. Decisions about accord itself are in `docs/adr/`. `CLAUDE.md` is a link to
this file: edit `AGENTS.md` only.

## Project Environment

- Go version: the `go` line in `go.mod`.
- **Standard library only.** No third-party module, no network at build time, no
  build step for the page. A new dependency is a decision: ask first, then record
  an ADR (`docs/adr/0001-accord.md`, section 2, says why).
- The page is three files in `internal/site/web/`, compiled into the binary.

**Where things are:**

- `cmd/accord`: the commands. `accord_test.go` drives them against a copy of the
  example and is where a new rule gets its test.
- `internal/project`: the core. `evaluate.go` is every rule, in one pass that all
  commands share. `actions.go` is every write accord makes.
- `internal/model`: the neutral model and its readers (data model JSON, SCXML,
  OpenAPI).
- `internal/site`: the data the page draws (`data.go`, `diagrams.go`), the static
  build and the local server.
- `internal/scaffold`: `accord init`, and `files/AGENTS.md`, the instructions
  accord gives to agents in other repositories.
- `internal/layout`, `internal/markdown`: self-contained, with their own tests.
- `examples/toolshed`: the example. It is also the test fixture, and it must
  stay in good standing: `make check` runs `accord check` on it.

**The constraint everything follows from:** the page and every command work
from one evaluation (`Project.Evaluate`). A rule lives there and nowhere else.
The page computes nothing about the project, and no command has a rule of its own.

## Where a Change Goes

| You need | It is | Read first |
| --- | --- | --- |
| A new rule, or a change to one | `internal/project/evaluate.go`, a row in `Rules` in `finding.go`, the method, and the agent instructions | `docs/method.md`, "The rules" |
| A new attribute or kind of element | `internal/model/model.go` (`Attributes`), then its reader | `internal/model/elements.go` |
| Something new on the page | The data in `internal/site/data.go`, then `web/app.js` | The comment at the top of `web/style.css` |
| A new command | `cmd/accord`, one function, one line in the table in `main.go` | `commands.go` |
| A change to what agents are told | `internal/scaffold/files/AGENTS.md` | `docs/method.md` |

## Working Rules

- **Done means `make check` passes.** Run it before you finish and report its last line.
- **A finding says what is wrong and what to do.** The `Fix` is written for an
  agent that sees nothing else. Name the command to run.
- **Every rule has a test that fails without it**, in `cmd/accord/accord_test.go`,
  told as a short story against the example. No mocks: the tests run the real
  commands on real files, and real git where history matters.
- **Never lower the bar to get to green.** Do not delete or loosen a test.
- When a rule changes, three texts change with it: `Rules` in `finding.go`,
  `docs/method.md`, and `internal/scaffold/files/AGENTS.md`.
- Output is deterministic: the same repository gives the same bytes. Sort what
  comes out of a map.
- Words on the page are for people who do not build software. Say "field", "state"
  and "decision", not "column", "node" and "record".
- Commit messages are Conventional Commits with a scope: `feat(rules): ...`,
  `fix(site): ...`, `docs(method): ...`.

## Build & Test Commands

```bash
make check      # everything. The definition of done
make build      # bin/accord
make test ARGS="-run TestDecideThenBuild ./cmd/accord"
make example    # the example's interface, in tmp/site
make fmt
```

To look at the page: `bin/accord -C examples/toolshed serve`, or build it and
open `tmp/site/index.html`.
