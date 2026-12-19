# Goal
OpenEmergence goal 2, "a living village": the village from goal 1 gets a real landscape, villagers who remember and like or dislike each other, a page drawn with PixiJS that works on a phone as well as a desktop browser, and a language-model mode that keeps the world running while the model thinks.

## How a person uses it
- Same commands as goal 1: `openemergence serve [--seed N] [--port P] [--load FILE] [--llm stub|URL --model NAME]`, `run`, `replay`. New flags: `--llm-parallel N` (how many model requests may be open at once, default 2) and `--llm-timeout D` (default 30s).
- **On a desktop browser** the page looks as in goal 1: the map on the left, the side panel on the right.
- **On a phone** (a page narrower than 700 CSS pixels, for example an iPhone at 390×844) the map fills the page width at the top, the controls (Pause/Play, speed, Rain, Save) sit in one row under it, then the selected villager, then the event feed. Nothing needs zooming or sideways scrolling, and every button is at least 44 CSS pixels tall. The page has a `viewport` meta tag (`width=device-width, initial-scale=1`).
- **Tapping or clicking** a villager selects it. A tap within one tile of a villager counts, so a finger can hit a villager on a small map. Tapping empty ground clears the selection.
- The selected villager's panel shows, besides goal 1's bars, carry and last 10 decisions: its **memories** (newest first) and its **friends and rivals** with their scores.
- The event feed marks where each decision came from: `Mira: eat — hunger 75, eating a berry (model)`, `(stub)`, or `(fallback: timeout)`.
- While a villager waits for the model, its panel says `thinking…` and it keeps doing its current action (or idles if that action ended). The clock keeps running.

## Success looks like
1. **Real PixiJS**: `web/vendor/pixi.min.js` and its `LICENSE` are committed, the page loads them, and the map, villagers, names and rain are drawn with PixiJS objects (`PIXI.Application`, `PIXI.Graphics`, `PIXI.Text`, `PIXI.Container`). Goal 1's plain-canvas drawing and its hand-written `Graphics`/`Text` look-alike classes are gone.
2. **It works on a phone**: a headless browser at 390×844 shows the phone layout above with the whole map visible, no horizontal scrolling, and readable names; at 1280×800 it shows the desktop layout. Tapping a villager in the 390×844 page selects it.
3. **A real landscape**: `openemergence serve --seed 1` shows lakes, forests and a river instead of scattered single tiles. `openemergence run --seed N --ticks 0 --metrics m.json` reports the terrain counts, and for seeds 1–20 every rule in "Terrain" below holds (a check runs them all).
4. **Memory and relationships change behaviour**: `openemergence run --seed 1 --ticks 10000 --metrics m.json` (stub) ends with all 10 alive, at least one pair of friends (score 30 or more) and at least one `give` action. The stub avoids a bush it remembers as empty: over the run, gathers that fail on an empty bush are fewer than with memory switched off (`--no-memory`).
5. **A slow model doesn't stop the world**: tests run `serve` against a fake OpenAI-compatible server that answers every request after 3 seconds. The clock still advances 2 ticks a second at 1×, never more than 2 requests are open at once, and over 600 ticks most decisions come from the model (the metrics count `model`, `stub` and `fallback` decisions). A server that answers in prose instead of JSON counts as a failed reply and triggers the fallback.
6. Goal 1's outcomes still hold, including exact replay: a save from a `serve` run on a real or fake model replays with `openemergence replay` to the same state hash, without calling a model.

## Facts about the target
OpenEmergence is an original game, so most of this section is the game's own rules. Facts about PixiJS and model servers are sourced in REFERENCES.md.

**Terrain** (generated from the seed, 64×64 as before):
- 2 to 4 lakes, each one connected patch of 12 to 40 water tiles.
- One river, 1 or 2 tiles wide, running from one edge of the map to the opposite edge. It has at least 2 fords: grass tiles across the river where villagers can cross.
- 3 to 6 forests, each one connected patch of 15 to 60 tree tiles.
- Every grass tile can reach every other grass tile, so nothing is cut off.
- The 16-tile field and the villagers' start positions are near the middle, on grass. The 20 berry bushes stand on grass next to a forest.
- No lone water tiles: every water tile touches at least one other water tile.

**Memory**:
- Each villager remembers up to 20 events, the oldest dropped first: what it ate, which villager it met and what they said, a bush it found empty (with the tile), rain starting, someone giving it food, someone taking the last berries of a bush it was walking to, and a death it saw.
- The model gets the villager's 8 newest memories plus every memory about the villagers next to it.
- The stub uses memory: it doesn't walk to a bush it found empty in the last 36 ticks. `--no-memory` turns memory off, for the comparison in outcome 4.

**Relationships**:
- Every pair of villagers has a score from −100 to 100 that starts at 0. One side's score of the other can differ from the reverse.
- Talking: +5 for both. Receiving food with `give`: +15 for the receiver's score of the giver. Another villager gathering the last berries of a bush this villager was walking to: −10 for this villager's score of that one.
- A score of 30 or more is a **friend**, −30 or less a **rival**. The panel lists both, and the model gets the scores of the villagers next to it.
- New action `give`: hand 1 carried food or berry to an adjacent villager. The stub gives when a friend next to it has hunger above 70 and it carries 3 or more items.

**Model requests**:
- Requests run in the background. At most `--llm-parallel` are open at once; other villagers that need a decision wait their turn and keep their current action meanwhile. A reply is applied at the tick it arrives, and the save records that tick, so replay stays exact.
- In headless `run`, the world waits for each reply instead, so a run gives the same result however fast the model is.
- Send `response_format: {"type": "json_object"}` and describe the reply's fields and allowed actions in the system message. Measured on 2026-12-19 against an OpenAI-compatible server running a Qwen 35B model: it ignored goal 1's `{"type": "json_schema", ...}` form and replied in prose, but it followed `json_object`. Replies took 1.5 to 19 seconds.
- Thinking models put their reasoning in `reasoning_content`; only `content` is parsed.

## Conventions
- PixiJS v8 pointer events: a display object gets `eventMode = 'static'` and a `pointertap` listener, which fires for both a mouse click and a finger tap (REFERENCES.md).
- The PixiJS canvas resizes with the page (`resizeTo`), and text renders at the device's pixel ratio so names stay sharp on a phone.
- Saves, metrics and the state hash cover memories and relationship scores. Goal 1 saves don't need to load.

## Done means
- CI runs everything goal 1's CI did, plus the terrain check for seeds 1–20 and the slow fake model test of outcome 5.
- A release on tag `v0.2.0`: the linux x86_64 binary on GitHub Releases with the CHANGELOG section as notes.
- The README covers the phone layout, memory, relationships, `give`, the new flags, and pointing `serve` at llama-server.

## Non-goals
Building, crafting and trading beyond `give`; births and aging; god powers other than rain; talking to villagers as god; pinch zoom and panning; sprite art and sound; accounts and hosting.

## Constraints
- Go 1.22 or newer, standard library only on the server.
- Frontend: plain JavaScript and PixiJS v8 (MIT). Commit the prebuilt `pixi.min.js` from the REFERENCES.md URL under `web/vendor/` with its MIT `LICENSE`. GOAL.md requires this file: it is not a forbidden download. No Node toolchain, no bundler, no CDN at runtime.
- Never commit build output, binaries, saves or metrics files.
