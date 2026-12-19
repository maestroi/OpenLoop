# Goal
OpenEmergence goal 3, "villagers who plan their day": each villager asks the language model for a plan each morning and runs its own routine in between, so a model server is asked about four times less often; the game uses a server with many slots fully; time can run as fast as the model keeps up; and a village can run for days, surviving restarts. A person sees how much of the village the model is really steering.

## How a person uses it
- Same commands as goal 2. New flags: `--llm-think off|on` (default off) and `--llm-max-tokens N` (default 300 for a decision, twice that for a day plan). `--llm-parallel N` is still there, but by default the game now asks the model server how many slots it has.
- `--day D` sets how long a game day lasts in real time at 1× (default `72s`, goal 1's 2 ticks a second). `--day auto` lets the game choose: time slows down when the model can't keep up and speeds up when it has room, between `--day-min` (default `72s`) and `--day-max` (default `30m`). The speed selector gets an **auto** choice next to 1×, 4× and 16×, and the panel shows the current pace, for example `1 day = 4 min (auto)`.
- `--autosave DIR` (default `autosave/` next to where the server was started) writes the world at 06:00 every game day and keeps the newest 7. `serve --resume DIR` continues from the newest one, so a village left running survives a restart of the server or the machine.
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
6. **A careless model can't starve the village**: tests run `serve` against a fake server that never answers `eat` (it always says `gather` or `move_to`). After 3 game days all 10 villagers are alive, because routine eating does not depend on the model. Deaths show in the event feed (`Ana died: starved`) and stay listed in the panel.
7. **Auto speed trades time for thinking**: with `--day auto` and the fake server slowed to 5 seconds a reply, the day gets longer and more than 90% of decisions and plans still come from the model (no fallback for slowness). With the stub, auto runs at `--day-min`.
8. **A village that keeps going**: tests run `serve --autosave DIR` through 3 game days at 16×, stop it, start `serve --resume DIR`, and the world continues from the newest autosave (same day, villagers, needs, memories and relationships). An autosave holds the whole world state, so resuming never replays history, and it stays under 1 MB for 10 villagers no matter how long the village has run.
9. Goal 2's outcomes still hold, including exact replay: a save records every plan and decision with its tick, so a replay never calls a model.

## Facts about the target
OpenEmergence is an original game, so this section is the game's own rules. Facts about llama-server are sourced in REFERENCES.md.

**When the model is asked** (anything else is routine or a plan step):
- At 06:00, or when a villager wakes after it: a **day plan**.
- When a plan step can't be done (the bush is empty, the target moved away), or the plan is finished: a **decision** (one action, as in goal 2).
- When a villager comes next to a friend, a rival, or a villager it hasn't met today: a decision (talk, give or carry on).
- Hunger above 90 or health below 30 with no food carried: a decision.
- Never twice within 6 ticks for the same villager, except for a failed step.

**Routine** (no model): eat when hunger is above 70 and food is carried; sleep from 22:00 until 06:00 or when energy is below 15. After a routine action, the villager goes back to its current plan step.

**What the model is told**: what a villager carries is named with what it does (`Carry: 3 berries, 1 food (eating one lowers hunger by 30)`), not just a count. The system message says what a `target` looks like: a villager's name, a place name (`field`, `bush 31,18`), or a tile as `"x,y"`. The game also accepts a tile sent as a list `[31, 18]` or an object `{"x": 31, "y": 18}`.

**Day plan reply**: JSON `{"goal": "...", "steps": [{"action": ..., "target": ..., "why": ...}, ...]}` with 3 to 6 steps, each one of the allowed actions. Steps that the engine refuses are skipped and noted in the feed. An empty or invalid plan triggers a decision instead, and if that fails too, the fallback.

**Auto speed**: every 10 real seconds the game looks at the model requests. If any request waited more than 3 seconds for a free slot, or more requests are waiting than the server has slots, the day gets 25% longer (up to `--day-max`). If no request waited and fewer than half the slots were busy, the day gets 25% shorter (down to `--day-min`). In auto mode a villager waiting for the model keeps its current action and never falls back because the model is slow, only on a timeout or an invalid reply.

**Autosave**: the world's full state (map, bushes, field, villagers with needs, carry, plans, memories and relationships, the clock and the seed's random generator state) plus the decisions since the previous autosave. Replay of a saved run works from any autosave onward.

**Stub**: makes day plans from the same rules it already follows (gather when food is low, farm when the field is ready, visit a friend), so outcome 1 can be measured without a model.

**Model server**:
- llama-server reports its slot count at `GET /props` (field `total_slots`). The URL is the server root, not under `/v1`. Other OpenAI-compatible servers may not have `/props`: the desk server tested on 2026-12-19 did not.
- llama-server takes `max_tokens` on `/v1/chat/completions` and `chat_template_kwargs: {"enable_thinking": false}` to turn off a thinking model's reasoning. Servers that ignore either still work.
- Measured on 2026-12-19 with goal 2's game on a 96-slot llama-server running Qwen3.5 9B: about 90% of decisions came from the model, but 9 of 10 villagers starved by day 3 while carrying 2 to 7 berries. Asked as a villager at hunger 95 carrying "3 items", the model chose `gather` or `move_to` every time, never `eat`. Its other failures were targets sent as a list (`[31, 18]`), which goal 2's game rejected as invalid JSON.
- Measured on 2026-12-19 with goal 2's game on the one-slot desk server: requests had no `max_tokens`, so with thinking on some replies ran for minutes. The game timed out and moved on, but the server kept generating those abandoned replies, so the slot stayed busy and later requests timed out or got HTTP 503 (the slot was taken). With `max_tokens` on every request this can't run away; a 503 counts as "no free slot" for auto speed, not as a failed model.
- Measured on 2026-12-19 against a Qwen 35B (3B active) server with a free slot: a goal-2 decision request (about 270 prompt tokens, 100 to 250 reply tokens) took 0.5 to 1.1 seconds, with or without thinking. Requests queued behind other work on a one-slot server took 10 to 19 seconds.

## Conventions
- Speed changes don't change the world: the same decisions at the same ticks give the same world at any pace.
- Plans, routine actions and asks are part of the save, the metrics and the state hash.
- The model panel updates with the rest of the page and works in the phone layout.
- Villager names never draw on top of each other: when two names would overlap, the later one moves up until it is clear, and at the 390×844 phone size every name stays readable. Goal 2's page still overlaps them when villagers stand close (for example around the field at the start of seed 1).

## Done means
- CI runs goal 2's checks plus outcomes 1, 3, 4, 6, 7 and 8 with the fake server.
- A release on tag `v0.3.0`: the linux x86_64 binary on GitHub Releases with the CHANGELOG section as notes.
- The README explains plans, routine, the model panel, auto speed, autosave and resume, the new flags, and how to run a small model for villagers on llama-server with many slots (`-np 8` and a context of 8 × 4096 with `-c 32768`; one slot needs about 4096 tokens).

## Non-goals
An economy (jobs, trade, prices, buildings, storage), births and a growing population, villagers who learn or change over time, and character tiers (main characters, townsfolk, crowd, one model server per tier): those are later goals. Several servers sharing one tier, distributed inference. More god powers, sprite art, sound, accounts, hosting.

## Constraints
- Go 1.22 or newer, standard library only on the server.
- Frontend: plain JavaScript and the vendored PixiJS v8, as in goal 2. No Node toolchain, no bundler, no CDN at runtime.
- Tests never call a real model: they use a fake OpenAI-compatible HTTP server.
- Never commit build output, binaries, saves or metrics files.
