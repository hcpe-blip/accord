---
title: Work Items, Not a Tracker
created: 2026-11-30
---

# 2. Work Items, Not a Tracker

* **Status**: Proposed
* **Date**: 2026-11-30
* **Deciders**: TBD
* **Builds on**: ADR 0001

## Context and Problem Statement

ADR 0001 kept work out of accord: "Jira tracks work. accord tracks what the
system is and the decisions that shape it." It named one risk: ending up with a
worse Jira.

The owner now runs autonomous coding agents (scheduled Claude Code routines) on
`markstack-agentic`, a project that uses accord. Each run has to find out what
to build next, without a person in the loop and without credentials for an
outside tracker. The owner decided that the agents' work items live in accord,
next to the decisions they build from: an agent reads the queue from the
repository, offline, and the owner sees the work and the decisions it waits for
in one interface.

The question is how to hold work items without becoming the tracker ADR 0001
warned about, and without weakening its core rule: only a person makes
something binding.

## Decision

### 1. A work item is a file, and its number is its order

`accord/work/NNNN-slug.md`, numbered like decisions. Front matter: `title`,
`status`, `needs` (decisions), `covers` (references), `context` (paths to
purpose material), and `ready_by` / `ready_on`, which only `accord ready`
writes. Body: `## Goal`, `## Done when` (a checklist), `## Out of scope`, and
an optional `## Log` that agents append dated lines to.

There are no assignees, priorities, estimates, due dates, sprints or comments.
The lowest-numbered ready item goes first.

### 2. Six states, and who may set each

`draft` (anyone), `ready` (a person: `accord ready`), `doing` and `review`
(whoever builds it, agents included: `accord work start` and `accord work
review`), `done` and `dropped` (a person: `accord work done` and `accord work
drop`). **Blocked** is derived, never stored: an item at ready or doing is
blocked while a decision under `needs` is not decided. An agent that raises a
decision adds it to `needs`, which blocks the item.

### 3. What a person agreed to is in the lock

`accord ready` records in `accord.lock` a hash of the goal, done when and out of
scope, and the list of needed decisions. `accord work done` and `accord work
drop` record that a person closed the item. A sync copies these entries and
never creates them, except for the baseline when there is no lock at all.

Three rules follow: `work-format`, `ready-without-decider` (an agreed or closed
status with no person behind it) and `ready-changed` (what was agreed differs
from the lock). Ticking a box, adding to the log and adding a needed decision
are not changes. `unknown-reference` and `duplicate-id` cover work items. Work
never fails the check for being open, and a done item whose references went
away is history, not an error.

### 4. The same four layers as deciding

The agent instructions say it, the hook refuses the commands and edits that make
work ready, done or dropped, the commands refuse an agent's session, and
`accord check --base` requires the commit that made an item ready to be
authored by its `ready_by`, and the commit that closed it by a decider. It also
holds agreed items to the base branch's lock, unless a person agreed again on
the branch.

### 5. One interface

`accord work`, `work next`, `work show` and `status` print text or JSON. The page
gets a Work view: items by state, blocked ones flagged, each linked to its
decisions and what it touches.

## Consequences

### Positive

* An agent loop needs nothing but the repository: `accord work next --json`
  gives the item, its checklist, the decisions it needs and what they touch.
* A blocked item shows exactly which decision, and whose, it waits for. The work
  queue and the decision queue are the same picture.
* An agent cannot promote its own work: it can draft, build and hand back, never
  agree or accept.

### Negative & Trade-offs

* This is the slope ADR 0001 warned about. Every field a tracker has will be
  asked for. The answer stays no; this ADR is what to point at.
* Work items duplicate whatever the team keeps in Jira. Nothing syncs the two.
  A team that plans in Jira has to choose which one an agent reads.
* The lock grows a section that changes with every `accord ready` and `accord
  work done`, so a person's merge request touches the lock, and two branches
  that close items can conflict there. One line per item keeps that small.
* "Done" is checked from commit authorship like a decision, so it carries the
  same weakness: someone with write access who commits as another person gets
  through. Branch protection and CODEOWNERS on `accord/work/` are the answer.
* The hash makes an agreed item rigid. A person who wants to change the
  checklist runs `accord ready` again, which is one more step than editing it.
* The order is the number. Reordering means renumbering files, which is
  deliberate friction, and is clumsy when it is really needed.
