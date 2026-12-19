# Goal
OpenEmergence goal 4, "a working village": the village gets resources, jobs, a shared storehouse, buildings and births, and the villagers run all of it themselves. They choose their jobs, propose what to build and carry the materials, with no orders from the player. The player watches the village grow (or fail) and can still make it rain.

## How a person uses it
- Same commands and flags as goal 3. A new world starts with **20 villagers**, one storehouse next to the field holding 20 food and 10 wood, and no houses.
- Next to the map, a **village panel** shows the storehouse stock (`food 34 · wood 12 · stone 5 · fish 3`), the population with births and deaths so far, and the open construction sites with their progress.
- A **villager list** shows every villager as one row: name, job, what it is doing now, and small hunger, energy and health bars. Tapping or clicking a row selects that villager, just like tapping it on the map. On a desktop the list is always visible. On a phone it is a tab under the map, next to the feed.
- On the map, buildings are drawn as distinct shapes with their name (house, storehouse, fishing hut, farm plot), and a construction site shows a progress bar. When a villager talks, its line appears over its head for 3 seconds.
- The feed shows the village's life: `Mira proposes a house by the river — the Kiran family sleeps outside (model)`, `house finished`, `Ana and Oskar have a child: Lio`, `Tomas died: starved`.

## Success looks like
1. **The village sustains itself without a model**: `openemergence run --seed 1 --ticks 4320 --metrics m.json` (stub, 30 game days) ends with nobody starved, at least 3 houses built, and a population of at least 25 (from 20). The metrics report, per game day, the population, births, deaths with their cause, the storehouse stock, the buildings, and how many villagers hold each job.
2. **Villagers choose their own work**: in the same run, every job is held by someone on some day, and the mix changes with need. On days when the storehouse holds less than 2 days of food, more villagers fish and farm than on days when it holds more than 5.
3. **Bad proposals can't break it**: tests run `serve` against a fake model that proposes buildings on water, in trees, far from the storehouse, without materials, and on top of each other. Every one is refused with a reason in the feed, and the world keeps running.
4. **The model's choices are visible**: against a fake model, the panel and feed show each villager's chosen job and the reason for each proposal. The selected villager's panel shows its job, its home (or `sleeps outside`) and its family.
5. **It stays affordable**: in outcome 1's run, villagers ask for a plan or decision at most 10 times per villager per game day on average, so 50 villagers fit a model server like the one goal 3 targets.
6. Goal 3's outcomes still hold: routine eating and sleeping, auto speed, autosave and resume, exact replay.

## Facts about the target
OpenEmergence is an original game, so this section is the game's own rules. They borrow the usual conventions of village-building games: gather, store, build from delivered materials, and grow when there is food and housing.

**Resources** (a villager carries up to 10 items of any kind):
- **Wood**: `chop` a tree next to the villager: 4 ticks of work give 2 wood, and the tree becomes a stump that grows back into a tree after 2 game days.
- **Stone**: terrain now has 2 to 4 rock outcrops of 6 to 20 rock tiles. `quarry` a rock tile next to the villager: 6 ticks of work give 1 stone. A rock tile holds 10 stone, then becomes grass.
- **Fish**: `fish` from a grass tile next to water: 6 ticks give 1 fish, or 4 ticks within 5 tiles of a fishing hut. Eating a fish lowers hunger by 30, like a berry or a crop.
- Berries and crops work as in goal 1.

**Storehouse**: `deposit` puts carried items into an adjacent storehouse, and `take` takes up to 10. A storehouse holds 100 items, and the village's capacity is the sum of its storehouses. A deposit that doesn't fit is refused. Routine eating takes food from the storehouse when a villager is next to it and carries none.

**Buildings**:

| Building | Wood | Stone | Work ticks | Effect |
|---|---|---|---|---|
| house | 10 | 4 | 12 | sleeps 4; sleeping in a bed restores 4 energy a tick instead of 3 |
| storehouse | 15 | 6 | 20 | +100 capacity |
| fishing hut | 8 | 0 | 10 | faster fishing within 5 tiles |
| farm plot | 4 | 0 | 6 | 8 more field tiles next to it |

- A building is 2×2 tiles (a farm plot 4×2) on grass, not touching water, trees, rock or another building, with its nearest tile at most 12 tiles from a storehouse.
- `propose` (a building type and a tile) opens a construction site if those rules hold, and is refused with a reason if not. At most 2 sites are open at once.
- Builders `deliver` materials from what they carry to the site. When all materials are there, `build` adds 1 work a tick. The building is done when its work is complete.
- A new house's beds go to villagers who sleep outside, families first. Villagers without a bed sleep outside.

**Jobs**: woodcutter, quarrier, fisher, farmer, builder, hauler (carries goods between storehouse, sites and workers), or none. A villager names its job in its day plan, and the job can change from one day to the next. The model gets the village's state: stock, open sites and what they still need, population, villagers sleeping outside, and how many hold each job. The stub chooses by need, using the rule in outcome 2.

**Families and births**:
- Two adults whose scores of each other are both 50 or more, who share a house with a free bed while the storehouse holds at least 2 food per villager, have a child. That happens at most once every 3 game days per house.
- A child has a name and personality from the seed. It eats but doesn't work, and becomes an adult with a job after 4 game days.
- The population can't pass 60.

**Model requests**: the actions above join goal 3's list. A day plan's steps can use them, and a proposal carries the building type, the tile and a reason.

## Conventions
- Everything new is part of the save, the metrics and the state hash; replay stays exact.
- The village panel, villager list and speech lines work in both the desktop and the phone layout.
- The map stays 64×64.

## Done means
- CI runs goal 3's checks plus outcomes 1, 2, 3 and 5.
- A release on tag `v0.4.0`: the linux x86_64 binary on GitHub Releases with the CHANGELOG section as notes.
- The README explains resources, jobs, the storehouse, buildings with their costs, families and births, and the new panels.

## Non-goals
Trade between villagers, prices and money; roads; seasons and winter; aging and dying of old age; fighting; character tiers; avatars, sprite art and animation; pinch zoom; god powers other than rain.

## Constraints
- Go 1.22 or newer, standard library only on the server.
- Frontend: plain JavaScript and the vendored PixiJS v8, as in goals 2 and 3. No Node toolchain, no bundler, no CDN at runtime.
- Tests never call a real model: they use a fake OpenAI-compatible HTTP server.
- Never commit build output, binaries, saves or metrics files.
