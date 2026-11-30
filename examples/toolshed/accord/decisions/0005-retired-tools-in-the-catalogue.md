---
title: Should retired tools stay in the catalogue?
class: decide
status: open
raised: 2026-11-27
raised_by: Priya Nair
decider: Marcus Lindqvist
affects:
  - entity:api.tools
  - endpoint:GET /tools
recommended: a
---

## Question

When a tool is taken off the shelf for good, should members still see it in the catalogue?

## Context

Retired tools show up today as never available, and members ask the desk when they will be back. Forty of the 620 tools are retired.

## Options

### a: Leave retired tools out

The catalogue lists only tools that exist. Members stop asking about tools that are gone. Someone who borrowed a tool last year will not find it and will not know why.

```accord
change endpoint:GET /tools
  description: Every tool on the shelf, with whether it can be borrowed right now. Retired tools are left out.
```

### b: Show them, marked as retired

Retired tools stay in the list with a mark, so members can see that the tool they remember is gone. The list gets longer with things nobody can borrow.

```accord
add field:api.tools.retired
  type: boolean
  description: True when the tool has been taken off the shelf for good.
```

## Recommendation

Option a. A catalogue is for finding something to borrow. The few members who look for a tool that is gone can be told at the desk.
