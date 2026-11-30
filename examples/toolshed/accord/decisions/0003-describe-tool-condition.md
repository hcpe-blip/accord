---
title: Say what the condition note on a tool is for
class: notify
status: noted
raised: 2026-11-10
raised_by: agent
affects:
  - field:lending.tool.condition
---

## What changed

The condition note on a tool now says in the data model what it holds and who writes it.

```accord
change field:lending.tool.condition
  description: What the last volunteer noted when the tool came back, such as a worn blade.
```

## Why

Two volunteers asked whether the note was for members to read. It is not: it is the desk's own note, and the description now says so.
