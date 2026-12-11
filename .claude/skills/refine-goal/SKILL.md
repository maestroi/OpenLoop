---
name: refine-goal
description: Use when writing, refining or reviewing the GOAL.md (brief) for an OpenLoop project, before creating a project or resetting a run, or when a run went wrong because the goal was vague, wrong about the target, or clashed with the loop's own rules.
---

# Refine an OpenLoop goal

The loop treats GOAL.md as ground truth it may never edit. Every session, check, QA verdict and blind `[ux]` play test is
judged against it. A guessed fact in GOAL.md costs hours: the models build it, test it and defend it. So a goal states
**how a person uses the product** and **sourced facts about the target**, and leaves all loop mechanics to the loop.

## Steps

1. **Ask only what changes the goal** (one question at a time, skip what the user already said):
   who uses it and how (where, which device/terminal, first command they type); what "done" means (playable? released?);
   hard constraints (language, dependencies, licences). Default the rest and say so.
2. **Source every fact about the target.** For each program, ROM, file format or protocol the goal names, fetch the
   primary source (the project's own metadata/README, the spec, the test suite's docs) and record: controls, what the
   program does, speed/timing, platform settings, what a correct screen looks like. Read the source literally, then
   translate it into what a *user* does: "keys 7 and 9" on a hex keypad are keyboard **A** and **D** under the
   platform's standard layout. A fact you could not source is written as "look up in REFERENCES.md", never guessed.
   For every program a person looks at, find a **reference picture** of its correct screens (the archive's screenshot
   or gif, the test suite's pass image) and list it in REFERENCES.md: a tester can only spot a missing part (a title
   logo) by comparing with a picture, not with a description.
3. **Write GOAL.md** in the shape below, then **REFERENCES.md** (one bullet per source URL from step 2, raw files
   preferred, a few words on what each proves).
4. **Check it** against the table below. Fix every hit before the run starts.

## GOAL.md shape (sections in this order)

```markdown
# Goal
<one sentence: the product, who uses it, where>

## How a person uses it
<the first command they type and what they see; the main loop of use; how they quit. Keys named as keyboard keys.>

## Success looks like
<3-6 outcomes a person can observe, each with a command that shows it>

## Facts about the target
<sourced facts per program/input: controls (keyboard keys), what it does, speed/settings; each with its source>

## Conventions
<platform standards to follow, e.g. the standard keyboard layout, file formats; one line each>

## Done means
<CI, a release on a version tag with binaries, install instructions; or say what is out of scope>

## Non-goals
## Constraints
<language, dependencies, licences, no build output in git>
```

## Check before starting a run

| Look for in the draft | Why it fails in the loop | Write instead |
|---|---|---|
| Controls named as internal codes ("hex keys 7 and 9") or not named | Models map digits literally; testers press the same wrong keys | Keyboard keys + the layout convention |
| A feature you believe the target has but did not source ("the player shoots") | QA reopens an item no session can meet | Only sourced behaviour; else "look up" |
| Settings named by a jargon flag ("Octo-default quirks off", "load/store quirk off") | Flag polarity is easy to read backwards: one run's model flipped it (FX65 left I unchanged, Danm8ku's logo vanished) | The behaviour itself, per setting: "FX55/FX65 advance I by x+1", "8XY6 shifts VX in place" |
| A screen described from memory ("title drawn in blocks", "[exact look unsure]") | Testers accept any plausible screen; Danm8ku's missing logo passed a pixel count and blind play | A reference picture per program in REFERENCES.md, and "matches <picture>" in the outcome |
| One speed/timing for all programs | Programs differ (one game 7 instr/frame, another 1000) | Per-program settings from their metadata |
| Only headless/proxy usage ("--frames N --screenshot") | The loop builds a test harness, not a product | "How a person uses it" first; headless only as a check |
| Rules about verify.sh, evidence scripts, ratchets, NOTES.md | verify.sh is written once by preflight and no session may edit it; the loop owns checks and evidence | Leave out: the loop plans checks per milestone |
| "Done" left implicit | `[devops]` stops at CI, nothing is released | A "Done means" section |
| Instructions to the models ("never claim...", "always paste...") | Duplicates and fights the loop's prompts | Describe the product, not the process |

## Common mistakes

- Writing the goal from memory of the target. Memory gave "shoots" for a game whose own description is "survive 8 waves".
- Copying a source's wording without translating it into the user's terms (keypad values vs keyboard keys).
- Putting supporting files (licences, ROM notes) in the repo with facts that disagree with GOAL.md: the loop treats
  them as editable and the models "correct" them. Keep facts in GOAL.md; keep other files to licences and provenance.
