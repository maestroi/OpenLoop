# Evidence viewer modal (design)

Approved 2026-12-12. Approach: reusable compare modal (not a separate route).

## Goal

Open proof evidence (ours / reference / diff / report text) in a modal for side-by-side compare, and make the web UI usable on a phone in the same pass.

## Interaction

- Clicking proof frames (Overview `ProofCard` or Proof `ProofRow`) opens `EvidenceViewer`.
- Header: check name, pass/fail (or pending) pill, Close. Esc / scrim / button dismiss (same shell as New project).
- Panes only when present:
  - **Ours** — image via `/evidence`
  - **Reference** — image
  - **Diff** — CSS difference overlay when both images exist
  - **Report** — `.txt` fetched as plain text into a monospace pane
- Desktop: responsive multi-column pane grid. Phone: stacked full-width, scroll inside the modal.
- List cards stay compact; ProofRow head click still expands trend/history.

## Mobile (same pass)

- Near full-viewport modal on narrow screens; fluid image widths (drop fixed 240px).
- Tighter padding; topbar nav wraps/scrolls; proof grid minmax fits phone width; avoid horizontal overflow.

## Non-goals

- No Go/API changes (png/ppm/txt already served).
- No deep-link route for a single check.
