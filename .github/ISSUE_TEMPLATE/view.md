---
name: A part of the view
about: A screen, a state or a component of skein's view, built to docs/agents/view-ui.md
title: "G-5xx: <what it shows, in plain words>"
labels: enhancement, "layer:L5 surfaces"
---

**Components:** <the components this uses, with their tickets>.

**What it shows**
- <one line per thing the frame draws,>

**States:** <ok, loading, empty, failed, unread, a lot, a little: whichever look different>

**Clicks:** <each click and what it does; "none" if none>

**Data:** <served: the API field; or not served: what the server would need. A part waiting on a field stays hidden live (V-10)>

**Rules it touches** (docs/agents/view-ui.md): <V-ids>

**Acceptance**
- The frames are in `site/test/reference/view.html` with made-up names (`acme`, `box`, `hub`, `builder-2`). `task parity` shows 0 differences at every size and in both themes, the stamp is committed, and the designer signs off the reference change.
- A journey in `e2e/journeys/` proves each click at 1512 and 390.
- `task page-tests` covers each state, read from the made-up machine (`e2e/page/machine.mjs`).
- No file goes over 300 lines (V-23), and no `any` is added (V-24).

**Depends on:** <tickets>. **Builds before:** <tickets>.
