# TODO (later): try Pi as the inner harness

Status: parked. Do this only after the qwenchip-8 run 2 finishes (it is the baseline).

## Why
Opencode's system prompt and tool set are heavy for small local models (context, tool-call mistakes). Pi is a minimal
harness (tiny prompt, read/write/edit/bash, extensible) and may suit Qwen4 / Caveling better. Unverified: check Pi's
current CLI, output format and provider support before estimating.

## Cost
- The driver depends on opencode's event stream: session stats (steps, tools, errors, ctx peak, tok/s), the live
  "recent calls" view, the stall watchdog, Web Search cancellation detection, permission config. A runner interface
  with a per-harness parser is needed (e.g. OPENLOOP_RUNNER=opencode|pi).
- Pi has no permission layer by default: the web rules (docs yes, no executables) and the role guards would need a
  harness-level or driver-level replacement.

## Plan
1. Finish qwenchip-8 run 2 on opencode; record baseline (greens/hour, attempts per green, tool errors, ctx peak).
2. Check Pi's CLI/output format; size the adapter.
3. Add the runner interface; rerun CHIP-8 from scratch on Pi with the same model on the same slot.
4. Compare the numbers the driver already logs. Switch only if Pi is clearly better.

Do not swap mid-run: it would muddy the comparison.

## Longer term: our own harness instead of wrapping one
Wrapping opencode is somewhat wasteful (its prompt/tools cost context; we parse its output for stats). Owning the inner
harness would let us get more out of small local models. Rough size: 1.5-3k lines of Go.

Parts: OpenAI-compatible client (streaming, tool calls, usage), agent loop, tools (read, write, forgiving edit, bash with
timeout + process-group kill, grep/glob, web fetch with the host allow-list), short small-model system prompt, simple
output truncation first (compaction later), per-role tool/path limits.

Gains: role limits enforced at the tool level (reviewer read-only, lead only steering files) instead of reset-after-the-fact;
exact stats straight from the API; real stall detection from the token stream; deterministic context (DIRECTION/LESSONS
injected by us); smaller prompts; one binary.

Hard parts: malformed tool calls from local models (repair + retry, llama.cpp chat template / --jinja), the edit tool's
forgiveness (whitespace, uniqueness), compaction for long sessions, ongoing maintenance of model quirks.

Path: runner interface -> minimal own runner (client, loop, read/write/edit/bash) behind it -> run CHIP-8 with the same
model -> add role limits and exact stats -> compare against opencode (and Pi) on the logged numbers.
Baseline for the comparison: qwenchip-8 run 2 on opencode (see INTERVENTIONS.md in that project).
