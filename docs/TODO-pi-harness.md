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
