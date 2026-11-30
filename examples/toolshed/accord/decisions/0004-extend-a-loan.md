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

Members ask the desk for a few more days almost every week. Should a member be able to extend a loan themselves, and if so how often?

## Context

Since the late fee was decided ([[decision:0002]]), a member who needs two more days has no way to ask for them and simply pays. Volunteers extend loans by hand today by editing the due date, which leaves no trace.

The answer changes the life of a loan ([[chart:loan]]) and what the app can offer, so it has to be settled before the fee is built into the app.

## Options

### a: No extensions

The due date is the due date. Members who need longer return the tool and borrow it again. Nothing has to be built, and volunteers keep getting asked.

### b: One extension of seven days, when nobody is waiting

A member can extend a loan once, by seven days, from the app, as long as no other member has asked for the same tool. The fee only starts after the extended date. Most requests the desk gets today would be covered.

```accord
add field:lending.loan.extended_until
  type: date
  nullable: true
  description: The new due date when the member has extended the loan. Empty when they have not.
change field:lending.loan.due_on
  description: The day the tool is due back. Set when the member collects it, and moved once if the loan is extended.
add transition:loan/out/loan.extend/out
  description: The member asked for seven more days and nobody is waiting for the tool.
add endpoint:POST /rpc/extend_loan
  summary: Keep a tool seven days longer
```

### c: Any number of extensions

A member can extend again and again while nobody is waiting. Popular tools would still circulate, but a tool nobody asks for could stay with one member for months, and the shelf would look emptier than it is.

```accord
add field:lending.loan.extensions
  type: integer
  default: 0
  description: How many times the member has extended this loan.
add transition:loan/out/loan.extend/out
  description: The member asked for seven more days and nobody is waiting for the tool.
add endpoint:POST /rpc/extend_loan
  summary: Keep a tool seven days longer
```

## Recommendation

Option b. It answers what members actually ask for, keeps tools moving, and is one small step that can be loosened later. Going from c back to b would mean taking something away from members.
