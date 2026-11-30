# accord

This folder keeps the project and the people it is built for looking at the
same system. It holds what the system is today, what has been proposed, what has
been decided, and the guide for the people who use it.

To read it, run `accord serve` in the repository and open the address it prints,
or open the hosted copy if the project publishes one.

| Path | What it is |
| --- | --- |
| `accord.json` | The project, where its model comes from, who decides, and how much may change without asking |
| `current/` | Today's data model, written by `accord snapshot` from the database |
| `decisions/` | One file per decision or notice. A decided decision is never edited: a later one supersedes it |
| `docs/` | The guide for end users |
| `work/` | One file per work item, in the order to build them. A person makes one ready, and says when it is done |
| `accord.lock` | What has been accounted for. Written by accord, like a package manager's lock file |

`accord check` applies the rules and is part of this project's checks.
`accord rules` lists them. People who decide: see `deciders` in `accord.json`.

Coding agents read `AGENTS.md` in this folder.
