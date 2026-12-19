# Goal
OpenEmergence: a village simulation that a person watches in their web browser. Ten villagers live on a small tile map, and each one chooses its next action by asking a language model. The person plays god by making it rain. One Go binary runs the simulation and serves the page.

## How a person uses it
- `openemergence serve` starts a new world (random seed, printed on the first line) and prints `open http://localhost:8080`. `--seed N` gives the same starting world every time, `--port P` changes the port, and `--load FILE` continues a saved world.
- The page shows the 64×64 tile map (grass, trees, water, berry bushes, a farm field), drawn with PixiJS. Villagers are coloured circles with their name above them and move smoothly between tiles. Simple shapes and colours are fine; no sprite art is needed.
- A side panel shows the day and the time of day, a **Pause/Play** button, a speed selector (1×, 4×, 16×), a **Rain** button, a **Save** button, and an event feed of the latest decisions ("Mira: gather berries (hungry)").
- Clicking a villager selects it. The panel then shows its name, its hunger, energy and health as bars, what it carries, its current action, and its last 10 decisions with the reason it gave.
- **Rain** makes it rain for one game day. Rain shows on the map, and crops on the field grow twice as fast while it lasts.
- **Save** writes the world to a file and shows the file's path in the panel. `Ctrl+C` in the terminal stops the server.
- Villager decisions come from a language model. `--llm stub` (the default) uses a built-in stand-in that needs no model. `--llm http://HOST:PORT/v1 --model NAME` uses any OpenAI-compatible chat completions server, for example llama.cpp's `llama-server`. If the model server is down, slow or returns nonsense, that villager does a safe fallback action, the feed says so, and the world keeps running.
- Headless, for checks: `openemergence run --seed N --ticks T [--llm ...] [--rain-at TICK] --save FILE --metrics FILE` runs without a page. `openemergence replay FILE` replays a save and prints the final state hash plus `replay ok` or the first tick where the state differs.

## Success looks like
1. **It runs and you can watch it**: after `openemergence serve --seed 1`, the page at localhost:8080 shows the map and 10 named villagers who walk, gather, eat, sleep at night and talk to each other when they meet. Selecting a villager shows its needs changing over time.
2. **Villagers survive on their own**: `openemergence run --seed 1 --ticks 10000 --metrics m.json` (stub) finishes with all 10 villagers alive. `m.json` reports, per game day, the population, the food stored and the count of each action.
3. **Rain matters**: two headless runs with the same seed and tick count, one with `--rain-at 0` and one without, show more harvested crops in the run with rain (from `--metrics`). On the page, pressing Rain shows rain and the field grows visibly faster.
4. **Saves and replays are exact**: `openemergence replay` on a save from outcome 2 prints the same state hash as the original run and `replay ok`. A save from a run on a real model replays without calling the model, because the save holds every decision. `serve --load` continues a saved world where it stopped.
5. **A real model works, and a broken one doesn't crash it**: pointed at an OpenAI-compatible server, villagers act on the model's replies, and the feed and the villager panel show the model's stated reasons. A server that is unreachable, times out or replies with invalid JSON or a disallowed action triggers the fallback (outcome in the feed) and never stops the world. Checks use a fake OpenAI-compatible HTTP server in the tests, not a real model.

## Facts about the target
OpenEmergence is an original game, so this section is the game's own rules. No outside spec exists.
- **Time**: one tick is 10 game minutes, so 144 ticks make a game day. Night runs from 22:00 to 06:00. At 1× speed the page runs 2 ticks a second.
- **Needs**: hunger, energy and health, each 0–100. Hunger rises by 1 a tick. Energy falls by 1 a tick while awake and rises by 3 a tick while asleep. Above 90 hunger or below 10 energy, health falls by 1 a tick; otherwise it recovers by 1 a tick up to 100. At 0 health a villager dies and stays on the map as a grave.
- **Food**: the map has 20 berry bushes. Each holds up to 5 berries and regrows 1 per 36 ticks (80 berries a day across the map). The farm field has 16 tiles. A planted tile ripens in 288 ticks (144 while it rains) and gives 2 food when harvested. Eating one berry or one food lowers hunger by 30, so a villager needs about 5 a day. A villager can carry 10 items. Villagers start with hunger 20, energy 80, health 100 and 3 berries.
- **Actions** (the only things a villager can do): `move_to` a tile or a named place, `gather` from an adjacent bush, `plant` or `harvest` on the field, `eat`, `sleep`, `talk` to an adjacent villager (with a short line of speech), `idle`. Movement is one tile a tick along a path that avoids water and trees. The engine checks every action and refuses impossible ones (gathering from an empty bush, eating with nothing carried).
- **When a villager asks the model**: only at events, never every tick: when its current action ends or fails, when hunger passes 70 or energy drops below 20, when another villager comes adjacent, and at 06:00 and 22:00. Between events the engine carries out the chosen action.
- **What the model gets and returns**: a chat completions request with a system message (the world's rules and the allowed actions) and a user message (the villager's name, personality line, needs, what it carries, nearby tiles and villagers, the time, and its last few decisions). It must reply with JSON `{"action": ..., "target": ..., "say": ..., "reason": ...}`. Constraining the reply to a JSON schema (`response_format`) is supported by llama-server; the exact request syntax is in REFERENCES.md. An invalid reply counts as a failure and triggers the fallback.
- **Fallback**: eat if hungry and carrying food, else sleep if it's night or energy is below 20, else idle. The same rule is the core of the stub.
- **Stub**: deterministic from the seed. It eats when hungry and carrying food, otherwise goes to gather or harvest when hungry, sleeps at night, talks to villagers it meets, and otherwise picks among the valid actions using the seeded random generator. It gives a short reason like a model would.
- **Villagers**: 10, each with a name and a one-line personality, both generated from the seed (a fixed list of names and traits is fine).
- **Determinism**: given the same seed, the same decisions and the same god actions at the same ticks, the world is identical. A save holds the seed, every decision with its tick, and every god action with its tick, so a replay never needs the model. The state hash covers every villager's needs, position and inventory and every bush and field.

## Conventions
- Go standard layout: `cmd/openemergence`, simulation in `internal/` with no network or file I/O.
- The page's files are embedded in the binary (`embed`), so one file is all a person needs.
- Saves and metrics are JSON.
- OpenAI chat completions request/response format for the model, base URL ending in `/v1`.

## Done means
- CI on push and pull request: `go vet`, `gofmt`, `go test` (including the fake model server), outcome 2 and outcome 4's replay check run headless.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes.
- A Dockerfile that builds and runs `openemergence serve`.
- README: how to run it, the page's controls, how to point it at llama-server, the headless commands and the game rules above.

## Non-goals
Aging, births and deaths from old age; inheritance; building, crafting and trading; long-term memory and reflection (the last few decisions are enough); god powers other than rain; talking to villagers as god; several model servers at once or distributed inference; sprite art and sound; accounts, multiplayer, hosting.

## Constraints
- Go 1.22 or newer, standard library only on the server (no web framework, no database).
- Frontend: plain JavaScript modules and PixiJS v8 (MIT). Commit PixiJS's prebuilt file under `web/vendor/` with its licence, from the REFERENCES.md URL. No Node toolchain, no bundler, no CDN at runtime.
- Written from scratch for this repo. No AI Town or Convex code.
- Never commit build output, binaries, saves or metrics files.
