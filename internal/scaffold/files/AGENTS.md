# accord: working in this repository

This repository uses accord. accord keeps the people this system is built for
(the business sponsor, the project managers, the end users) looking at the same
system you are building: its data model, its statecharts, its API, and the
decisions that shaped them. They read it in a browser. You keep it true.

`CLAUDE.md` and `GEMINI.md` in this folder are links to this file: edit `AGENTS.md` only.

## The one idea

Three things are always kept apart:

- **Today**: the system as the code has it. Generated, never written by hand.
- **Drafted**: what an open decision proposes. Nobody has agreed to it. It is not built.
- **Planned**: what a decided decision settled. It may be built, exactly as decided.

A change to the data model, a statechart or the API moves from drafted to
planned only when a named person decides. You never make that move for them.

## What is in this folder

| Path | What it is | Who writes it |
| --- | --- | --- |
| `accord.json` | The project, its sources, who decides, and the policy | People only |
| `current/` | Today's data model, from the database | `accord snapshot` only |
| `decisions/NNNN-title.md` | One decision or notice per file | You raise them. A person decides |
| `docs/*.md` | The guide end users read | You, and people |
| `work/NNNN-title.md` | One work item per file: what to build next | You write drafts and move them to doing and review. A person makes them ready, done or dropped |
| `accord.lock` | What has been accounted for | `accord sync`, `decide`, `confirm`, `ready` only |

## Work items

The work to build lives in `work/`, next to the decisions it builds from. The
number is the order: the lowest ready number goes first.

```bash
accord work next             # what to build now. --json for all of it in one go
accord work show NNNN        # the item, the decisions it needs, what it touches
accord work start NNNN       # ready -> doing
accord work review NNNN      # doing -> review, when every box under Done when is ticked
```

`accord work next` gives the item already being built, if there is one. Finish
that first. When it says nothing is ready, stop and say so: do not pick a draft.

| State | Means | Who sets it |
| --- | --- | --- |
| `draft` | Being written | You or a person. `accord work new "title"` writes the skeleton |
| `ready` | A person agreed to it. It may be built | A person: `accord ready` |
| `doing` | Being built | You: `accord work start`. Also back from review |
| `review` | Built, waiting for a person to look | You: `accord work review` |
| `done`, `dropped` | Closed | A person: `accord work done`, `accord work drop` |

While you build an item:

- Build what `## Goal` and `## Done when` say, and nothing under `## Out of scope`.
- Tick a box under `## Done when` when it is true.
- Add a dated line to `## Log` for what you did and what you found: `- 2026-12-01 Built the table. The API waits for 0007.`
- Do not change the goal, the checklist, the out of scope or `needs`. They are
  what a person agreed to. If they are wrong, say so in the log and to the user.
- A change the item needs may still need a decision. Ask `accord class` as always.

**When you find a question only a person can answer**, raise a decision
(`accord raise`), add it to the item's `needs` as `decision:NNNN`, add a line to
the log, and stop. The item is now **blocked**: `accord work next` skips it until
the decision is decided. Move on to the next item. You may add to `needs`. You
never remove from it.

## Before you change the data model, a statechart or the API

1. Look at what is already settled: `accord status`, then `accord show <reference>`
   for what you are about to touch. It lists the decisions about it and the pages
   that describe it. Read the decisions it names.
2. Ask which class the change is:

   ```bash
   accord class add field:lending.loan.extended_until
   accord class change field:lending.loan.due_on description
   accord class remove endpoint:DELETE /loans
   ```

   | Class | Means | You |
   | --- | --- | --- |
   | `autonomous` | Nobody outside the team would notice | Make the change |
   | `notify` | Stakeholders should see it, and need not approve it | Make the change, and log a notice |
   | `decide` | A person has to choose | Raise a decision, and do **not** build it |

   The policy in `accord.json` sets the classes. You do not edit it. If you think
   it is wrong for this project, say so to the user.

## A change that needs a decision

```bash
accord raise "May a member keep a tool longer?"      # creates decisions/NNNN-....md
```

Then fill in the file. You are writing for a busy person who is not a developer
and will give it two minutes.

- **Question**: what you need to know, in their words, in one or two sentences. Ask
  about the outcome ("May a member keep a tool longer?"), not about the
  implementation ("Add an extended_until column?").
- **Context**: why it came up and what is blocked. Three to six sentences.
- **Options**: at least two. Leaving things as they are is usually one. For each,
  say what it means for users, what it costs, and what it makes harder later.
  Under each option that changes the system, an `accord` block lists exactly what
  it changes.
- **Recommendation**: which one you would choose and why. Set `recommended:`.
- `decider:` is one of the people in `accord.json`. `affects:` lists what the
  question is about, even where no option changes it.
- When `accord check` says the decision touches what an earlier one shaped, read
  the earlier one and name it under `builds_on` (you keep it) or `supersedes`
  (you replace it).

Then stop building that change. Do other work that does not depend on the answer.
In your final message, name each decision that is waiting, who it waits for, and
what it blocks.

**One question per decision, and few decisions.** Bundle changes that only make
sense together. Never raise a decision for something the policy lets you do
yourself: a person who is asked too often stops answering.

## A change you may make and log

```bash
# make the change in the code, then:
accord snapshot                                       # when the database changed
accord raise --notice "Say what the condition note is for"
# fill in: what changed, in one or two plain sentences, the accord block, and why
accord sync
accord check
```

A notice records something that **has been done**. Its `accord` block says what
the system now is, and `accord check` compares it with the system.

## The change notation

A change says what the element becomes. One change per element, attributes
indented under it. A value left empty removes the attribute.

````markdown
```accord
add field:lending.loan.extended_until
  type: date
  nullable: true
  description: The new due date when the member has extended the loan.
change field:lending.loan.due_on
  description: The day the tool is due back, after any extension.
add state:loan/overdue
  description: The due date has passed and the tool is not back.
add transition:loan/out/loan.due_passed/overdue
remove endpoint:DELETE /loans
```
````

| Kind | Reference | Attributes |
| --- | --- | --- |
| `entity` | `entity:schema.table` | `kind` (table or view), `description` |
| `field` | `field:schema.table.column` | `type`, `nullable`, `key`, `default`, `references` (schema.table.column), `description` |
| `chart` | `chart:name` | `initial`, `description` |
| `state` | `state:chart/state` | `kind` (state, final, parallel), `parent`, `initial`, `entry`, `exit`, `description` |
| `transition` | `transition:chart/from/event/to` | `cond`, `description`. Use `-` for no event or no target |
| `endpoint` | `endpoint:METHOD /path` | `summary`, `description`, `deprecated`, `tags`, `params`, `request`, `responses` |

A rename is a `remove` and an `add`. Removing a table removes its columns: one
`remove` is enough. `accord show` lists every reference that exists.

## After every change

```bash
accord snapshot      # only when the database schema changed
accord sync          # record what the rules allow
accord check         # the gate
```

**Done means `accord check` passes**, next to the project's own checks. Report its
last line. If it cannot pass because a person has to act, say exactly that.

## What check tells you, and what to do

| Finding | What happened | Do this |
| --- | --- | --- |
| `unaccounted-change` | The system changed and no decision or notice explains it | The message says which class it needs. For `decide`: take the change out and raise a decision |
| `differs-from-decision` | What is built is not what was decided | Build what was decided. If the decision is wrong, raise one that supersedes it, and wait |
| `stale` on a page | Something the page describes changed | Read the page against the change, correct it, then `accord confirm doc:<page>` |
| `stale` on an open decision | The ground moved under a question | Check the question, options and changes still hold, correct them, then `accord confirm decision:NNNN` |
| `stale` on a decided decision | A decision was made before something changed | Tell the decider. You do not confirm it |
| `decided-changed` on an ADR | A settled ADR was edited | Restore it from git. To change course, write a new ADR with `* **Supersedes**:` |
| `stale` on a chart, a view or an endpoint | Something it depends on changed | Check it is still right, change it if not, then `accord confirm <reference>` |
| `prior-decision` | An earlier decision shaped what yours touches | Read it. Add it to `builds_on` or `supersedes` |
| `needs-decision` | A notice carries more than the policy allows | Take the change out and raise a decision |
| `notice-not-made` | A notice describes something the system does not show | Make the change, or correct the notice |
| `impossible-change` | A proposed change does not fit the system | Correct the reference or the kind of change |
| `decided-changed` | A decided decision was edited or deleted | Restore it from git |
| `hand-edited` | Something under `current/` was edited | Change the code, then `accord snapshot` |
| `lock-outdated` | The lock is behind | `accord sync` |
| `format`, `incomplete-decision` | A decision or a page is not in the fixed format, or lacks what a decider needs | The message names the line. `accord raise` writes a correct skeleton |
| `unknown-reference` | A reference points at nothing | Correct it, or remove it if the thing is gone. `accord show` lists what exists |
| `duplicate-id` | Two decisions, or two work items, have the same number | Give the newer one the next free number |
| `decided-state` | The outcome fields of a decision contradict each other | You do not write outcome fields: take them out |
| `work-format` | A work item is not in the fixed format, or a ready one has no goal or checklist | The message names the line. `accord work new` writes a correct skeleton |
| `ready-without-decider` | A work item says ready, doing, review, done or dropped, and no person made it so | Put the status back to what it was and tell the user. A person runs `accord ready` |
| `ready-changed` | What a person agreed to in a work item changed: goal, done when, out of scope, or a removed need | Restore it from git. If it must change, tell the user: a person runs `accord ready` again |
| `decided-by` | In CI: a decision was decided, or work made ready, done or dropped, in a commit that is not a decider's | Take that commit out and tell the decider |
| `config`, `source` | `accord.json` or a source of today's system cannot be read | A source: generate it again. The config: tell the user |

`accord confirm` is a statement that you looked. Look first.

## What you never do

- **Decide.** Never run `accord decide`, never write `status: decided`, `decided:`,
  `decided_by:` or `decided_on:`, never set an ADR's status to Accepted or Rejected
  or write its `Decided` line, and never confirm a decided decision. Deciding
  belongs to the person named as decider.
- **Build ahead of a decision.** Nothing an option of an open decision would
  change is built before that decision is decided, and then only the chosen option.
- **Edit a decided decision or a settled ADR.** To reverse or amend it, raise a new
  decision, or write a new ADR, that supersedes it.
- **Make work ready, done or dropped.** Never run `accord ready`, `accord work done`
  or `accord work drop`, and never write `status: ready`, `done` or `dropped`,
  `ready_by:` or `ready_on:` into a work item.
- **Edit `accord.json`, `accord.lock` or anything under `current/`.**
- **Make a finding go away without fixing it.** Do not delete a decision, a page,
  a link or a reference to get to green, do not reword a notice into something
  that is not true, and do not log as a notice what the policy says a person decides.

If a rule stops you from doing what the user asked, say which rule and what it
needs. Do not look for a way around it.

## Technical decisions (ADRs)

When `accord.json` sets `adrs` (such as `"adrs": "docs/adr/*.md"`), accord also
keeps the project's architecture decision records: the engineering choices
(a runtime, a library, how the checks work) that change nothing stakeholders see
in the data model, the statecharts or the API. They are written for the people
who build the system, in the project's own ADR format, and they get the same
sign-off as a decision:

```markdown
# 5. A Web Frontend in the Monolith

* **Status**: Proposed
* **Date**: 2026-11-30
* **Deciders**: Hans-Christian
* **Supersedes**: ADR 0002
```

- You write an ADR with `* **Status**: Proposed` and a decider from `accord.json`
  under `* **Deciders**:`. Its decider accepts or rejects it with
  `accord decide adr:NNNN accept`, or on the page `accord serve` opens. accord
  writes `* **Decided**: <date> by <name>`.
- **You never write `Accepted`, `Rejected` or a `Decided` line**, and you never
  build what a proposed ADR proposes. Do other work, and in your final message name
  each ADR that is waiting, and for whom.
- A settled ADR is never edited, and never marked superseded by hand. To change
  course, write a new ADR with `* **Supersedes**: NNNN`. Once it is accepted,
  accord shows the old one as superseded.
- A decision that rests on an engineering choice names it: `builds_on: [adr:0005]`.
- Do not raise a decision for an engineering choice, and do not write an ADR for
  something stakeholders would notice: that is a decision.

## Pages for end users

A page under `docs/` starts with front matter and names what it describes:

```markdown
---
title: Borrowing a tool
summary: From finding a tool in the catalogue to bringing it back.
order: 1
covers:
  - chart:loan
  - endpoint:POST /rpc/request_loan
---
```

In the text, `[[state:loan/overdue]]` links to that part of the system, and
`[[state:loan/overdue|overdue]]` does so with your own words (inside a table,
write the bar as `\|`). Whatever a page
names this way, it is checked against: when it changes, the page goes stale
until someone has read it again.

Pages are Markdown as GitHub renders it: headings, lists, tables, quotes, code,
links and images. Raw HTML is shown as text, not interpreted.

Write for the person who uses the system, not the one who builds it: what they
can do, what they will see, what happens next. Say plainly when something is
decided but not live yet.

## Commands

```bash
accord status                 # what is waiting: decisions, planned changes, things to look at again
accord show [reference|kind]  # what exists, or everything about one thing
accord class <change>         # the class of a change, before you make it
accord raise "title"          # start a decision.  --notice for a notice
accord withdraw NNNN --reason "..."   # an open question that went away
accord confirm <reference>    # you looked at it again after something it depends on changed
accord work next              # the work item to build now.  accord work for all of them
accord work start NNNN        # and accord work review NNNN
accord snapshot               # write today's data model from the database
accord sync                   # record what the rules allow
accord check                  # the gate
accord rules                  # every rule, in a sentence
accord serve                  # the interface, locally
```
