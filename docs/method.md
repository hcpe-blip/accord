# The method

accord is one way of working, the same in every project: a folder in the
repository, a command that checks it, and instructions that teach coding agents
to keep it true. This page is the whole method. The README has the short version.

## What it is for

On a project built with coding agents, the code moves faster than the people it
is built for can follow. The sponsor, the project managers and the end users each
carry a slightly different, slightly old picture of the system. Agents make
choices that nobody outside the session ever sees.

accord gives everyone one picture and one record:

- **what the system is**: its data model, its processes (statecharts) and its API,
  taken from the code;
- **what it will become**: the same three, with what is proposed and what is
  decided drawn on top;
- **what is waiting on whom**: the questions an agent has raised for a person;
- **what was settled**: every decision, who made it, and what it changed;
- **what it means for users**: the guide, kept in step with the system.

### Where it stops, and Jira starts

accord tracks the truth of the system and the decisions that shape it. It does
not track work. If something answers "who does what by when", it belongs in the
project's tracker. If it answers "what is the system, what will it become, and
what stops us knowing", it belongs here.

That is why a decision here has no assignee, priority, due date or comment
thread, and why there is no inbox. It has a question, options, one person who
answers, and an outcome. The work that follows becomes tickets that link to it.

## The three layers

Everything is drawn in up to three layers.

| Layer | What it is | Where it comes from | Who can change it |
| --- | --- | --- | --- |
| **Today** | The system as the code has it | Generated from the code | Nobody, by hand |
| **Drafted** | What an open decision proposes | The options of the decision | Whoever raised it, until it is decided |
| **Planned** | What a decided decision settled and nobody has built yet | The chosen option | Nobody: it is superseded, not edited |

There is one copy of the system, not three. Drafted and planned are changes laid
over today, and each change belongs to one decision. When a planned change is
built, the code catches up with it and it becomes part of today.

## The folder

Every repository has the same folder, so an agent or a person who knows one
project knows them all.

```
accord/
  accord.json            the project, its sources, who decides, the policy   (people)
  current/model.json     today's data model                                  (accord snapshot)
  decisions/NNNN-*.md    one decision or notice per file                     (agents raise, people decide)
  docs/*.md              the guide for end users                             (agents and people)
docs/adr/NNNN-*.md       the technical decisions, where the project keeps them (agents propose, people decide)
  accord.lock            what has been accounted for                         (accord sync, decide, confirm)
  AGENTS.md              the instructions for coding agents                  (accord init)
```

Statecharts and the API document stay where the project already keeps them:
`accord.json` points at them.

### Where today comes from

| Part | Source | How |
| --- | --- | --- |
| Data model | The database | `accord snapshot` runs the project's command, which prints the model as JSON. `accord adapter postgres` is a ready-made query. Any command will do |
| Processes | SCXML files | Read as they are. A comment right before a state or a transition becomes its description |
| API | OpenAPI 3 or Swagger 2, in JSON | Read as it is |

The snapshot is committed, so the hosted copy and `accord check` need no
database. Where CI has one, `accord snapshot --check` proves the committed
snapshot is what the code gives.

Write the comments in the database and in the statecharts for stakeholders.
They are what the interface shows.

## References

Everything points at everything else through typed references. This is what lets
a rule follow a change to what depends on it.

| Kind | Written as |
| --- | --- |
| A table or view | `entity:lending.loan` |
| A column | `field:lending.loan.due_on` |
| A process | `chart:loan` |
| A state | `state:loan/overdue` |
| A move between states | `transition:loan/out/loan.return/returned` |
| An API operation | `endpoint:GET /loans` |
| A page of the guide | `doc:borrowing-a-tool` |
| A decision | `decision:0007` |

`accord show` lists every reference that exists.

## Decisions

A decision is a file. It asks one question of one named person.

````markdown
---
title: May a member keep a tool longer?
class: decide
status: open
raised: 2026-11-24
raised_by: agent
decider: Dana Whitfield
affects:
  - chart:loan
  - entity:lending.loan
builds_on: [0001, 0002]
recommended: b
---

## Question
Members ask the desk for a few more days almost every week. Should a member be
able to extend a loan themselves, and if so how often?

## Context
...

## Options

### a: No extensions
What it means and what follows from it.

### b: One extension of seven days, when nobody is waiting
What it means and what follows from it.

```accord
add field:lending.loan.extended_until
  type: date
  nullable: true
add transition:loan/out/loan.extend/out
add endpoint:POST /rpc/extend_loan
```

## Recommendation
Option b, because ...
````

The front matter is the part the rules read. The body is for the decider. The
`accord` block under an option is what that option changes in the system: it is
what gets drawn as drafted, and later as planned.

### The life of a decision

| From | To | Who | How |
| --- | --- | --- | --- |
| nothing | open | An agent or a person | `accord raise "the question"` |
| open | decided | The named decider, and nobody else | `accord decide NNNN <option>`, or on the page `accord serve` opens |
| open | withdrawn | Whoever raised it | `accord withdraw NNNN --reason "..."` |
| decided | superseded | The decider of a later decision | The later decision names it under `supersedes` and is decided |

Decided, withdrawn and superseded are final. A decided decision is never edited:
to change the outcome, a new decision supersedes it. What it had planned and
nobody had built yet is then void.

### Three classes of change

Not every change needs a person. The policy in `accord.json` puts each kind of
change in one of three classes.

| Class | For | The agent |
| --- | --- | --- |
| `autonomous` | What nobody outside the team would notice | Makes the change |
| `notify` | What stakeholders should see and need not approve | Makes the change and logs a **notice** |
| `decide` | What a person has to choose | Raises a decision and does not build it |

A notice is a decision record with `class: notify`: what changed, why, and the
`accord` block. It sits in the same log as the decisions.

Out of the box everything is `decide` except wording: a changed description, or
the summary and tags of an endpoint, is `notify`. A project relaxes this where
people can see it:

```json
"policy": {
  "field.add": "notify",
  "field.change.default": "notify",
  "endpoint.change.description": "autonomous"
}
```

A key is a kind (`entity`, `field`, `chart`, `state`, `transition`, `endpoint` or
`*`), then `add`, `remove`, `change` or `change.<attribute>`. `default` sets the
rest. `accord class <change>` answers for one change.

Getting this right is what keeps the method fast. Too strict, and people are
asked so often that they stop answering. Too loose, and stakeholders are
surprised. Start strict and relax what turns out to be noise.

## Technical decisions

Not every decision is a stakeholder's. Which runtime, which library, how the
checks work: these are engineering choices, written by and for the people who
build the system, and most projects already keep them as architecture decision
records (ADRs) in their own folder. They change nothing accord can compare with
the system, so they do not belong in the decision log a sponsor reads: a person
asked engineering questions stops answering.

What they lack without accord is a sign-off. An ADR that says "Proposed" for
months, a "Deciders: TBD" nobody fills in, an agent that builds what an ADR
proposes because nothing says it may not, an accepted ADR quietly rewritten.
So accord gives ADRs the same rules as decisions, and nothing more:

- `"adrs": "docs/adr/*.md"` in `accord.json` tells accord where they are. Files
  whose name does not start with four digits (a README, a template) are left alone.
- An ADR has a field list under its title: `* **Status**:` (Proposed, Accepted or
  Rejected), `* **Date**:`, `* **Deciders**:` (people from `accord.json`), and
  optionally `* **Supersedes**:`.
- One of its deciders settles it, once, with `accord decide adr:NNNN accept` (or
  `reject`) or on the page. accord writes `* **Decided**: <date> by <name>` and
  takes the file's hash into the lock.
- A settled ADR is never edited. A later accepted ADR that names it under
  Supersedes replaces it, and the page shows it as superseded. Nobody marks it so
  by hand.
- A decision that rests on an ADR names it under `builds_on: [adr:0005]`, and the
  page links the two both ways.

The page shows ADRs under **Technical**, apart from the decision log: the
stakeholders can see why the system is built the way it is without being asked
about it.

## The rules

`accord check` applies them. `accord rules` prints them. They come in four groups.

### 1. What may change, and when

| This | Changes only when |
| --- | --- |
| `current/` | `accord snapshot` writes it from the code |
| The data model, a statechart, the API | A decided decision plans the change, or a notice logs it where the policy allows one |
| An open decision | Any time, by whoever raised it |
| The outcome of a decision | The named decider records it, once |
| A decided or withdrawn decision | Never |
| The outcome of an ADR | One of its deciders records it, once |
| An accepted or rejected ADR | Never |
| `accord.json` | A person changes it |
| `accord.lock` | `accord sync`, `decide` or `confirm` writes it |

A change to the system that nothing accounts for fails with
`unaccounted-change`. What is built but is not what was decided fails with
`differs-from-decision`.

### 2. What has to be looked at again

When something changes, what depends on it goes **stale** and fails the check
until someone has looked at it and confirmed it.

| When this changes | This goes stale | Who confirms |
| --- | --- | --- |
| A table, a column, a state, a move, an endpoint | Every page of the guide that covers it | Whoever updates the page |
| The same | Every open decision that affects it or would change it | Whoever raised the decision. Until then it cannot be decided |
| The same | Every decided decision with a change still to build on it | The decider, or a new decision supersedes it |
| The `when` side of a link | The `recheck` side: a chart when its table changes, a view when the tables it reads change, an endpoint when its view changes | Whoever makes the change |
| A decision is superseded | Every page that covers it, and every decision that builds on it | As above |

Links are declared in `accord.json`, and the snapshot adds the ones it can see
in the database (a view reads its tables):

```json
"links": [
  { "when": "entity:lending.loan", "recheck": "chart:loan", "why": "the chart is the life of a loan" }
]
```

`accord confirm <reference>` records that someone looked. It is a statement, and
it is in the lock, where a reviewer sees it.

### 3. Old decisions are faced, not forgotten

A new decision that touches what an earlier decision shaped must name it, under
`builds_on` (it stays) or `supersedes` (it goes). The check says which ones. So
nobody has to remember what was decided about a table a year ago: raising a
question about it puts the old answers on the table.

### 4. The files are well formed

Decisions, ADRs and pages follow the fixed format, references point at things
that exist, proposed changes fit the system, every decision for a person has a
question, at least two options, a recommendation and a decider, and every
proposed ADR names a decider from `accord.json`.

## The lock

`accord.lock` is to these rules what a lock file is to a package manager. It
holds the system as the decisions explain it, the hash of every decided
decision, which planned changes have been built, and what each dependent thing
depended on when it was last confirmed.

Nobody edits it. `accord sync` moves it forward where the rules allow and
nowhere else: it will not explain away a change, and it will not confirm
something stale. It is committed with the change it belongs to, and its diff is
readable: one line per element.

## Who is kept to the rules, and how

The rules are enforced in four layers. Each one catches what the one before
could let through.

| Layer | Where | What it does |
| --- | --- | --- |
| Instructions | `accord/AGENTS.md` | Teaches the agent the method: classify first, raise instead of building, never decide |
| Hooks | The agent's harness runs `accord hook` | Stops an edit to the lock, the snapshot, the config, a decided decision or a settled ADR, an edit that writes an outcome into a decision or an ADR, and `accord decide`, at the moment the agent tries. Sends the agent back once if it finishes with the check failing |
| The check | `accord check`, locally and in the project's own checks | Every rule above, from the files as they are |
| The base check | `accord check --base origin/main` in CI | What only history shows: a settled decision or ADR that was rewritten, a decision or ADR settled in a commit that is not its decider's, a change the main branch's lock does not account for |

The first two make the right thing the easy thing. The last two are the gate.
The base check is the one that cannot be talked around, because the base commit
is on the server and the branch cannot rewrite it.

What this does not do: it does not stop a person with write access from
committing as someone else. Protect the main branch, require review for
`accord/accord.json` and `accord/decisions/` in CODEOWNERS, and sign commits if
that matters to you.

## Setting up a project

```bash
accord init --project "Toolshed" --decider "Dana Whitfield, Programme lead" --adapter postgres
```

This writes the folder, the agent instructions and the hook configuration, finds
the statecharts and the API document, and records the system as it is for the
baseline. Then:

1. **Snapshot.** Point `snapshot.model` in `accord.json` at how this project
   reaches its local database, and run `accord snapshot`, `accord sync`,
   `accord check`.
2. **Deciders.** List the people who decide, with the addresses they commit with.
   One decider per decision: name the person who owns the outcome, not a group.
3. **Links.** Declare what depends on what: each chart on its table, each
   endpoint on what it serves.
4. **Policy.** Leave it strict to begin with.
5. **Checks.** Add `accord check` to the project's own check, and to CI:

   ```yaml
   # GitLab CI
   accord:
     script:
       - git fetch origin "$CI_DEFAULT_BRANCH"
       - accord check --base "origin/$CI_DEFAULT_BRANCH"
       - accord snapshot --check        # where the job has a database
   ```

6. **Owners.** In CODEOWNERS, give `accord/accord.json` and `accord/decisions/`
   to people.
7. **Hosting.** Publish `accord build` from the main branch, for example as
   GitLab Pages. `accord build --single` gives one file to mail or attach.

## A day with it

**An agent is asked to let members extend a loan.** It runs `accord status` and
`accord show entity:lending.loan`, and reads the two decisions about loans. It
asks `accord class add field:lending.loan.extended_until` and is told: decide.
It raises decision 0004 with three options and a recommendation, runs
`accord sync` and `accord check`, and carries on with work that does not depend
on the answer. Its final message says that 0004 waits for Dana and what it blocks.

**Dana opens the interface.** The overview shows 0004 waiting for her. She reads
the question and the options, presses "Show on the drawings" to see what option
b adds to the loan process, chooses b and writes a sentence. The file and the
lock change. She commits them.

**The agent builds it.** The drawings now show the change as planned. The agent
adds the column, runs `accord snapshot` and `accord sync`: the change is
accounted for and marked as built. `accord check` now says the loan chart and
the page "Borrowing a tool" have to be looked at again. The agent updates the
page, confirms both, and the check passes.

**A reviewer** sees one merge request: the migration, the decision that allowed
it, the page that explains it, and a lock diff that says what was accounted for.

## Reading it

`accord serve` opens the interface for the repository you are in and reloads
when files change. A decider can record a decision there. Started from an
agent's session, it is read-only.

`accord build` writes the same interface as static files. A hosted copy cannot
write, so it shows how to decide instead.

The overview answers "what is waiting, and for whom". The data model and the
processes are drawings: ink for today, blue for planned, red and dashed for
drafted, each change marked with the number of its decision. The legend switches
the layers. Clicking anything shows what it is, what is on its way, the
decisions about it, the pages that explain it and what depends on it.

## Limits

- The API document is read as JSON. Convert YAML in the step that generates it.
- The data model needs a command that prints it. PostgreSQL has a ready-made
  one. Other databases need a query or a script of their own.
- A rename is a removal and an addition.
- The hooks see edits and shell commands they recognise. A shell command they do
  not recognise gets through to the check, which is why the check is the gate.
- The drawings are laid out automatically. Nobody can move a box.
- Pages and decisions are Markdown close to what GitHub renders, from accord's
  own renderer. Raw HTML is shown as text. There are no footnotes, and a bare
  `www.` address is not turned into a link. Inside a table, the bar in
  `[[reference|label]]` is written `\|`.
