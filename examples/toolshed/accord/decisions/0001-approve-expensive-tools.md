---
title: Who may borrow the expensive tools?
class: decide
status: decided
raised: 2026-10-05
raised_by: Priya Nair
decider: Dana Whitfield
affects:
  - chart:loan
  - entity:lending.tool
recommended: b
decided: b
decided_by: Dana Whitfield
decided_on: 2026-10-09
---

## Question

Two table saws came back damaged in September. Should every member be able to borrow every tool on request, or should someone look at requests for the tools that are expensive to replace?

## Context

About one tool in ten costs more than 1,500 kr. to replace. Those are also the tools that are easiest to hurt yourself with. Today a request is approved the moment it is made.

## Options

### a: Lend every tool on request

Nothing changes. It stays quick for members, and the library keeps carrying the cost of damage to the expensive tools.

### b: A volunteer approves the expensive tools

A request for a tool above a replacement cost limit waits until a volunteer says yes or no. Cheap tools are still approved at once. Members wait up to a day for about one request in ten, and volunteers get a short list to go through each morning.

```accord
add field:lending.tool.replacement_cost
  type: numeric(8,2)
add state:loan/awaiting_approval
add state:loan/declined
  kind: final
add transition:loan/requested/loan.needs_approval/awaiting_approval
add transition:loan/awaiting_approval/loan.approve/approved
add transition:loan/awaiting_approval/loan.decline/declined
add endpoint:POST /rpc/approve_loan
```

## Recommendation

Option b. It puts a person in front of the loans where damage costs the most, and leaves nine requests in ten exactly as fast as they are now.

## Outcome

Go with b. Start with a limit of 1,500 kr. and look at it again after the winter.
