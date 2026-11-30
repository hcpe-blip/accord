---
title: Reminders Go Out From a Queue
created: 2026-11-26
---

# 2. Reminders Go Out From a Queue

* **Status**: Proposed
* **Date**: 2026-11-26
* **Deciders**: Marcus Lindqvist

## Context

Members are to be reminded before a tool is due. Sending a message from inside a
database transaction would send it even when the transaction is rolled back.

## Decision

A reminder is a row in a queue table, written in the same transaction as the
loan. A small worker sends what is in the queue after the transaction commits.

## Consequences

* A reminder is sent at least once, and never for a loan that did not happen.
* The worker is one more thing to run.
