# References

- https://raw.githubusercontent.com/pixijs/pixijs/dev/package.json — package `pixi.js`, version 8.x, licence MIT.
- https://raw.githubusercontent.com/pixijs/pixijs/dev/README.md — v8 usage: `const app = new Application(); await app.init({ background, resizeTo: window }); document.body.appendChild(app.canvas);`.
- https://cdn.jsdelivr.net/npm/pixi.js@8/dist/pixi.min.js — the prebuilt v8 file to commit under `web/vendor/` (global `PIXI`). Check the path exists before you rely on it.
- https://raw.githubusercontent.com/pixijs/pixijs/dev/LICENSE — the MIT licence to commit next to it.
- https://platform.openai.com/docs/api-reference/chat/create — the chat completions request (`model`, `messages`, `response_format`) and response (`choices[0].message.content`).
- https://raw.githubusercontent.com/ggml-org/llama.cpp/master/tools/server/README.md — llama-server: OpenAI-compatible `/v1/chat/completions`, "Schema-constrained JSON response format", and `--json-schema`. Look up the exact `response_format` syntax and the default port here.
- No reference picture exists, because OpenEmergence is an original game. The screen layout in GOAL.md ("How a person uses it") is the reference: map, named villagers, a side panel with clock, Pause/Play, speed, Rain, Save, event feed, and the selected villager's bars.
