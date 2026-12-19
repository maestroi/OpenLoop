# References

- https://cdn.jsdelivr.net/npm/pixi.js@8/dist/pixi.min.js — the prebuilt PixiJS v8 file to commit as `web/vendor/pixi.min.js` (about 900 KB, global `PIXI`).
- https://raw.githubusercontent.com/pixijs/pixijs/dev/LICENSE — the MIT licence to commit as `web/vendor/LICENSE`.
- https://raw.githubusercontent.com/pixijs/pixijs/dev/README.md — v8 setup: `const app = new Application(); await app.init({ background, resizeTo: window }); document.body.appendChild(app.canvas);`.
- https://pixijs.com/8.x/guides/components/events — v8 events: `eventMode`, `pointertap` and the other pointer events, which work for mouse and touch.
- https://raw.githubusercontent.com/pixijs/pixijs/dev/src/events/FederatedEventTarget.ts — `eventMode` values: `'static'` (emits events and is hit tested), `'dynamic'`, `'passive'`, `'auto'`, `'none'`.
- https://raw.githubusercontent.com/ggml-org/llama.cpp/master/tools/server/README.md — llama-server: `/v1/chat/completions` and `response_format` (`{"type": "json_object"}`, plain or with a `schema`).
- https://platform.openai.com/docs/api-reference/chat/create — the chat completions request (`model`, `messages`, `response_format`) and response (`choices[0].message.content`).
- No reference picture exists, because OpenEmergence is an original game. The layouts in GOAL.md ("How a person uses it") are the reference.
