---
title: A Folder, a Check and an Agent Pack
created: 2026-11-30
---

# 1. A Folder, a Check and an Agent Pack

* **Status**: Proposed
* **Date**: 2026-11-30
* **Deciders**: TBD
* **Builds on**: the design conversation of 2026-11-30, and the conventions of
  `markstack-agentic` (ADRs 0001 to 0004 there)

## Context and Problem Statement

On a project built with coding agents, the developers, the project managers, the
sponsor and the end users each carry their own version of the system. Agents
make choices nobody outside the session sees. We want one interface between the
two sides, usable on every project, that shows the data model, the statecharts
and the API as they are, as drafted and as planned, lists the decisions waiting
for a person, logs what was decided and what it touched, and carries the guide
for end users.

Two things were required from the start: hard rules about what may change when
and what a change forces to be looked at again, and strong instructions that
teach agents to work this way. One risk was named: ending up with a worse Jira.

## Decision

### 1. The repository is the source of truth, and the interface only renders it

Every project gets the same folder, `accord/`, one command, `accord`, and one
agent pack. The interface is a pure rendering of the repository: `accord serve`
locally, `accord build` as static files. There is no server with state and no
database of its own.

Jira tracks work. accord tracks what the system is and the decisions that shape
it. A decision has a question, options, one decider and an outcome. It has no
assignee, priority, due date or comment thread, and nothing here notifies anyone.

### 2. Go, standard library only

The tool is one static binary with the page compiled in. It imports nothing
outside the standard library, including for YAML, Markdown and graph layout.

* Decisions and pages use a strict part of YAML for front matter (`key: value`
  and lists) that accord parses itself. Any YAML tool reads it the same way.
* Changes are written in a small line notation inside the decision
  (`add field:... / type: date`), not in a second file format.
* The data model is JSON, the API document is JSON, statecharts are SCXML.
* Markdown is rendered by `internal/markdown`, and drawings are laid out by
  `internal/layout`, both written for this.

This costs code we maintain (about 5,000 lines for the two, plus their tests) and buys a tool
that can be pinned by checksum in any project's tools image, audited in an
afternoon, and built without a network. It also follows the house rule that a
dependency is a decision.

### 3. One model, three layers

There is one copy of the system, generated from the code and never edited by
hand. Drafted and planned are changes laid over it, each belonging to one option
of one decision. Whether a change is drafted, planned or built is derived from
the state of its decision and of the code, never set by hand.

### 4. The lock

`accord/accord.lock` records what has been accounted for: the system as the
decisions explain it, the hash of every decided decision, which planned changes
have been built, and the fingerprints of what each dependent thing depended on
when it was last confirmed. Rules compare the files with the lock, so they need
no history and no server, and their answer is the same on every machine.

### 5. Three classes of change, set by people

Each kind of change is `autonomous`, `notify` or `decide`, by a policy in
`accord.json` that only people edit. The default is strict: everything is
`decide` except wording. An agent cannot lower its own bar.

### 6. Only the named decider decides, enforced in four layers

1. The agent instructions say so.
2. The agent's hooks refuse `accord decide`, an edit that writes an outcome, and
   edits to the lock, the snapshot, the config and decided decisions.
3. `accord decide` runs only for a person at a terminal, and `accord serve` only
   accepts a decision when a person started it.
4. `accord check --base` in CI reads git history: a decision decided on the
   branch must be decided in a commit authored by its decider, what was settled
   on the main branch must be unchanged, and the system is accounted for from
   the main branch's lock, not the branch's.

Layers 1 to 3 make the right path the easy one. Layer 4 is the gate.

## Consequences

### Positive

* One method for every project: the folder, the commands and the agent
  instructions are identical, and only the snapshot command differs.
* Stakeholders see the system and what is on its way without reading code, and
  see exactly which decision each pending change belongs to.
* An agent cannot quietly change what stakeholders would notice, and cannot
  answer its own questions.
* Old decisions are faced when something they shaped is touched again, without
  anyone having to remember them.
* The guide cannot silently fall behind the system.

### Negative & Trade-offs

* We own a YAML subset, a Markdown renderer and a layout engine. The Markdown
  dialect is close to GitHub's and not identical. Nobody can move a box in a drawing.
* The lock is one more generated file in every merge request, and two branches
  that touch the same element conflict in it. `accord sync` resolves it.
* A hosted copy cannot write, so deciding needs a copy of the repository or an
  edit where the repository is hosted.
* Layer 4 trusts commit authorship. Someone with write access who commits as
  another person gets through. Branch protection, CODEOWNERS and signed commits
  are the answer to that, outside this tool.
* The hooks recognise edits and a handful of shell patterns. Other harnesses
  than Claude Code get the instructions and the check, and no hooks yet.

## Open questions

* **The name.** `accord` is a working name, as is the module path.
* **How a decider decides without a checkout.** Today: a local `accord serve`,
  `accord decide`, or an edit in the Git host. A hosted service that commits on
  the decider's behalf would be a new system with credentials, and is not proposed.
* **Rollout.** `markstack-agentic` is the natural first project. Adding the
  binary to its tools image and its check is a decision for that repository.
