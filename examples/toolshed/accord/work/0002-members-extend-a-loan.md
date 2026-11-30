---
title: Members extend a loan from the app
status: ready
needs: [decision:0004]
covers:
  - chart:loan
  - field:lending.loan.extended_until
  - endpoint:POST /rpc/extend_loan
context: [accord/docs/late-returns.md]
ready_by: Dana Whitfield
ready_on: 2026-11-26
---

## Goal

A member who needs a tool a little longer can extend the loan from the app, without asking at the desk, as decision 0004 settles it. The late fee only starts after the new due date.

## Done when

- [ ] A member can extend a loan in the way decision 0004 decides, and is refused when that is not allowed.
- [ ] The late fee counts from the extended date.
- [ ] The guide page "Late returns" says how to extend a loan.

## Out of scope

Extending on someone else's behalf at the desk. Volunteers keep doing that by hand.

## Log

- 2026-11-26 Ready, by Dana Whitfield.
