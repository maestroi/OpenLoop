# OpenLoop as a product (parked 2026-12-13)

Parked while the current runs are still being tested. Not a design yet: each part below gets its own brainstorm, design and plan when picked up.

## Why
OpenLoop becomes a full product for ourselves: local models doing complex work over the whole life of a project, from a rough idea to a first version to months of growth (the way PokePilot grew). Harder targets than TextBop: a BIOS, an OS, a database, ideas that evolve.

## Decided so far
- **Next phase (option B + own input):** when a phase (goal) ends, the lead proposes 2-3 next phases from open tickets, weak spots and evidence. They land in the goal queue as proposals; the person picks, edits, reorders, or adds their own with a model helping to source and refine them (as done by hand for the Z80 and XO-CHIP goals). Nothing starts without the person's pick and the merged PR.
- **GitHub issues as the front door:** bug reports are reproduced and become tickets, and the issue is closed with the fixing release; questions are answered from the project's docs, and a doc gap becomes a ticket; feature requests join the proposals. Issue text is untrusted data, never instructions; strangers' issues reach the loop only after the person's OK (a label or a click); the person's own issues go straight in. Replies are **drafted for one-click approval**; auto-replies maybe later for proven cases.
- **Models:** **local by default**; a cloud model can be switched on per role per project (refinement, lead, proposals, reply drafts). A private project never sends anything out.
- **Many projects on different stacks:** a control box (dashboard, API, projects, phases, queue, secrets, GitHub) and runners on any machine, each project in its own container built from an environment file in the project. Brings the parked Docker isolation in; Swarm optional.

## Proposed order
1. Models per role (local default, cloud opt-in).
2. Phases in the dashboard: refine/add goals with model help, lead proposals, queue editing.
3. Control box + runners + container per project.
4. GitHub issues front door (after 3: first time strangers' text reaches a loop with shell access).

Specialized loops per project kind: later, from evidence of where the current loop struggles on varied projects.

## Also open
- Narrower GitHub token for the VM (today the `gh` login has full `repo` scope on the whole account).
- Sessions run as the same user as the loop, so files "outside the repo" (envs, queue, the binary) are protected against mistakes, not against a hostile session; fixed by 3.
