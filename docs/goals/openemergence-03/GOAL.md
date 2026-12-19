# Goal
OpenEmergence goal 3, "villagers who plan their day": each villager asks the language model for a plan each morning and runs its own routine in between, so a model server is asked about four times less often, and the game uses a server with many slots fully. A person sees how much of the village the model is really steering.

## How a person uses it
- Same commands as goal 2. New flags: `--llm-think off|on` (default off) and `--llm-max-tokens N` (default 300 for a decision, twice that for a day plan). `--llm-parallel N` is still there, but by default the game now asks the model server how many slots it has.
- When `serve` starts with a model URL, it prints one line about the server, for example `model server: 8 slots` or `model server: slot count unknown, using 2`.
- Each morning a villager gets a **day plan** from the model: a goal for the day ("stock up berries for Ana") and 3 to 6 steps. The selected villager's panel shows the plan and marks the current step. The event feed shows `Mira plans: stock up berries for Ana (model)`.
- **Routine** actions happen without asking the model: eating when hungry and carrying food, sleeping at night or when exhausted. The feed marks them `(routine)`.
- A **model panel** shows the model's state: requests open and waiting, the average reply time, and the share of the last game day's decisions that came from the model (`model 82% · routine 12% · fallback 6%`). Without a model it says `stub`.

## Success looks like
1. **Fewer requests**: `openemergence run --seed 1 --ticks 1440 --metrics m.json` (stub) reports how often villagers asked for a decision or a plan. It averages at most 80 asks per game day for the 10 villagers. Goal 2's design asked about 245 times a day. All 10 villagers are still alive after 10000 ticks.
2. **Plans drive the day**: in the same run, most of each villager's daytime actions are steps of its plan or routine, not single decisions. The metrics count `plan step`, `routine`, `decision` and `fallback` actions.
3. **Slots are used**: tests run `serve` against a fake OpenAI-compatible server whose `GET /props` reports `"total_slots": 8` and which answers each request after 0.5 seconds. The game prints `model server: 8 slots`, the fake server sees up to 8 requests at once and never more, and at 4× speed most decisions and plans come from the model. Against a fake server without `/props`, the game uses 2.
4. **Token limits and thinking are sent**: the fake server sees `max_tokens` on every request, and `"chat_template_kwargs": {"enable_thinking": false}` unless `--llm-think on` is given.
5. **The model panel is honest**: with the fake server slowed to 5 seconds a reply, the panel's model share drops and the fallback share rises. With it at 0.5 seconds, the model share is above 70% at 1×.
6. Goal 2's outcomes still hold, including exact replay: a save records every plan and decision with its tick, so a replay never calls a model.

## Facts about the target
OpenEmergence is an original game, so this section is the game's own rules. Facts about llama-server are sourced in REFERENCES.md.

**When the model is asked** (anything else is routine or a plan step):
- At 06:00, or when a villager wakes after it: a **day plan**.
- When a plan step can't be done (the bush is empty, the target moved away), or the plan is finished: a **decision** (one action, as in goal 2).
- When a villager comes next to a friend, a rival, or a villager it hasn't met today: a decision (talk, give or carry on).
- Hunger above 90 or health below 30 with no food carried: a decision.
- Never twice within 6 ticks for the same villager, except for a failed step.

**Routine** (no model): eat when hunger is above 70 and food is carried; sleep from 22:00 until 06:00 or when energy is below 15. After a routine action, the villager goes back to its current plan step.

**Day plan reply**: JSON `{"goal": "...", "steps": [{"action": ..., "target": ..., "why": ...}, ...]}` with 3 to 6 steps, each one of the allowed actions. Steps that the engine refuses are skipped and noted in the feed. An empty or invalid plan triggers a decision instead, and if that fails too, the fallback.

**Stub**: makes day plans from the same rules it already follows (gather when food is low, farm when the field is ready, visit a friend), so outcome 1 can be measured without a model.

**Model server**:
- llama-server reports its slot count at `GET /props` (field `total_slots`). The URL is the server root, not under `/v1`. Other OpenAI-compatible servers may not have `/props`: the desk server tested on 2026-12-19 did not.
- llama-server takes `max_tokens` on `/v1/chat/completions` and `chat_template_kwargs: {"enable_thinking": false}` to turn off a thinking model's reasoning. Servers that ignore either still work.
- Measured on 2026-12-19 against a Qwen 35B (3B active) server with a free slot: a goal-2 decision request (about 270 prompt tokens, 100 to 250 reply tokens) took 0.5 to 1.1 seconds, with or without thinking. Requests queued behind other work on a one-slot server took 10 to 19 seconds.

## Conventions
- Plans, routine actions and asks are part of the save, the metrics and the state hash.
- The model panel updates with the rest of the page and works in the phone layout.

## Done means
- CI runs goal 2's checks plus outcomes 1, 3 and 4 with the fake server.
- A release on tag `v0.3.0`: the linux x86_64 binary on GitHub Releases with the CHANGELOG section as notes.
- The README explains plans, routine, the model panel, the new flags, and how to run a small model for villagers on llama-server with many slots (`-np 8` and a context of 8 × 4096 with `-c 32768`; one slot needs about 4096 tokens).

## Non-goals
An economy (jobs, trade, prices, buildings, storage) and villagers who learn or change over time: that is the next goal. More god powers, sprite art, sound, accounts, hosting.

## Constraints
- Go 1.22 or newer, standard library only on the server.
- Frontend: plain JavaScript and the vendored PixiJS v8, as in goal 2. No Node toolchain, no bundler, no CDN at runtime.
- Tests never call a real model: they use a fake OpenAI-compatible HTTP server.
- Never commit build output, binaries, saves or metrics files.
