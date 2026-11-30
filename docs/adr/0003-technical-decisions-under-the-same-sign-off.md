---
title: Technical Decisions Under the Same Sign-off
created: 2026-11-30
---

# 3. Technical Decisions Under the Same Sign-off

* **Status**: Proposed
* **Date**: 2026-11-30
* **Deciders**: Hans-Christian
* **Builds on**: [ADR 0001](0001-accord.md)

## Context and Problem Statement

The projects accord serves keep their engineering choices as architecture decision records in
`docs/adr/`. In `markstack-agentic` all five say "Status: Proposed, Deciders: TBD". Nothing records
who approved one, nothing stops an agent from building what one proposes, and nothing stops an
accepted one from being rewritten. accord already enforces exactly that for its own decisions.

Moving ADRs into `accord/decisions/` is the wrong fix. A decision there is written for a sponsor
who gives it two minutes, and is checked against the data model, the statecharts and the API. An
ADR is engineering reasoning that changes none of those: as a decision it would be a signature with
nothing to check, in a queue where stakeholders learn to stop answering.

## Considered Options

1. **ADRs stay where they are, and accord gives them the decision rules.** The same sign-off, a
   separate place on the page.
2. **ADRs become accord decisions.** One log, read by people who cannot answer half of it.
3. **Leave ADRs alone.** No sign-off, as today.

## Decision

Option 1.

* `"adrs": "docs/adr/*.md"` in `accord.json` points accord at them. Files whose name does not start
  with four digits are left alone.
* accord reads the field list these repositories already write under the title: Status (Proposed,
  Accepted, Rejected), Date, Deciders, Supersedes. It adds one field, `Decided`, which only it writes.
* The rules are the decision rules, reused: a proposed ADR names deciders from `accord.json`
  (`incomplete-decision`); only one of them settles it, with `accord decide adr:NNNN accept|reject`
  or on the page (`decided-state`); a settled ADR's hash is in the lock and it never changes
  (`decided-changed`); in CI, it is settled in its decider's own commit (`decided-by`); the hook
  stops an agent writing Accepted, Rejected or Decided.
* Superseding is computed, never written: a later accepted ADR names the old one under Supersedes.
* A decision may rest on an ADR: `builds_on: [adr:0005]`. The page links the two both ways.
* The page shows ADRs under **Technical**, apart from the decision log.

## Consequences

### Positive

* An engineering choice has a named owner and a recorded yes or no, checked the same way as every
  other decision, with no new rule names to learn.
* Stakeholders can read why the system is built as it is without being asked about it.

### Negative & Trade-offs

* accord now depends on one ADR layout: a field list of `* **Name**: value` under the title. A
  project with another layout has to adopt it, or leave `adrs` unset.
* Nothing checks that code follows an accepted ADR, or waits for a proposed one: an ADR changes
  nothing accord can compare with the system. That stays with the agent instructions and review.
* A project that turns this on finds every ADR without a named decider failing the check until a
  person names one.
