# Evidence Viewer Implementation Plan

> **For Claude:** Implement inline in this session (user asked to build immediately).

**Goal:** Modal compare viewer for proof evidence (images + txt) and a mobile layout pass.

**Architecture:** New `EvidenceViewer.vue` dialog; `ProofCard` / `ProofRow` open it on frame click; fetch report text via existing `/evidence`; CSS-only mobile fixes in `styles.css`.

**Tech Stack:** Vue 3 + Vitest + existing dialog pattern + `/evidence` endpoint

---

### Task 1: EvidenceViewer (TDD)

**Files:**
- Create: `web/src/components/EvidenceViewer.vue`
- Modify: `web/src/components/proof-logs.test.ts`

### Task 2: Wire ProofCard + ProofRow

**Files:**
- Modify: `web/src/components/ProofCard.vue`
- Modify: `web/src/components/ProofRow.vue`

### Task 3: Mobile CSS

**Files:**
- Modify: `web/src/styles.css`

### Task 4: Verify

Run: `cd web && npm test -- --run`
Run impeccable detect on changed Vue/CSS files.
