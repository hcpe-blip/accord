---
title: What happens when a tool comes back late?
class: decide
status: decided
raised: 2026-10-26
raised_by: agent
decider: Dana Whitfield
affects:
  - chart:loan
  - entity:lending.loan
builds_on: [0001]
recommended: b
decided: b
decided_by: Dana Whitfield
decided_on: 2026-11-02
---

## Question

One loan in six comes back after its due date, and the next member in line is left waiting. What should happen when a tool is late?

## Context

Today nothing marks a loan as late: the desk finds out when the next member turns up. Whatever is chosen, the system first has to know that a loan is overdue. The options differ in what follows from that.

## Options

### a: Mark it overdue, and nothing more

The desk and the member can both see that a loan is overdue. There is no consequence. It costs nothing to run and is unlikely to change how often tools come back late.

```accord
add state:loan/overdue
  description: The due date has passed and the tool is not back.
add transition:loan/out/loan.due_passed/overdue
add transition:loan/overdue/loan.return/returned
```

### b: A late fee per day, with a cap

The member owes a small fee for each day the tool is late, up to a cap, and sees what they owe in the app. Volunteers take the payment when the tool comes back. Someone has to handle the money and the occasional argument about it.

```accord
add state:loan/overdue
  description: The due date has passed and the tool is not back.
add transition:loan/out/loan.due_passed/overdue
add transition:loan/overdue/loan.return/returned
add field:lending.loan.late_fee
  type: numeric(6,2)
  nullable: true
  description: What the member owes for bringing the tool back late. Empty when it came back in time.
add endpoint:GET /members/{id}/fees
  summary: List what a member owes
```

### c: Suspend the member after three late returns

No money changes hands. A member who is late three times in a year cannot borrow for a month. It is harsh on members who are late by a day, and volunteers will be asked to make exceptions.

```accord
add state:loan/overdue
  description: The due date has passed and the tool is not back.
add transition:loan/out/loan.due_passed/overdue
add transition:loan/overdue/loan.return/returned
add field:lending.member.late_returns
  type: integer
  description: How many loans this member has returned late in the last twelve months.
```

## Recommendation

Option b. A small fee is the mildest consequence that members actually notice, and other tool libraries report that late returns halve with it. Option c punishes the wrong people.

## Outcome

b, with 10 kr. a day and a cap of 100 kr. Volunteers may waive it.
