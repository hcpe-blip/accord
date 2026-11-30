---
title: The Lending Desk Runs on PostgreSQL
created: 2026-11-10
---

# 1. The Lending Desk Runs on PostgreSQL

* **Status**: Accepted
* **Decided**: 2026-11-12 by Marcus Lindqvist
* **Date**: 2026-11-10
* **Deciders**: Marcus Lindqvist

## Context

The lending desk keeps members, tools and loans, and the rules between them: a
member borrows at most three tools, a tool is out with one member at a time. The
volunteers who run it change every few months, so the rules must hold whoever
writes the code.

## Decision

The data and its rules live in PostgreSQL. The rules are constraints and
statecharts in the database, and the API is served from views.

## Consequences

* A rule cannot be skipped by a client that forgets it.
* The team needs one person who is at home in SQL.
