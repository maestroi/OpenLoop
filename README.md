# openloop

Generic loop driver: reads PLAN.md, spawns a fresh `opencode` session per unchecked increment, verifies tests, marks done.

Usage: `openloop <repo-dir>`

Requires `opencode` on PATH and a PLAN.md with `- [ ]` checkboxes.
