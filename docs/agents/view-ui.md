# How the view's page is built

These are the rules for `site/`, for anyone, agent or person, who adds to the view or writes
a ticket for it.

Each rule says what holds it:
- **checked**: a rule in `site/scripts/check-layers.mjs`, run by `task layers` in `task check`.
- **tested**: a test, a journey, a page-test.
- **review**: nothing holds it but the person reading the PR.

A view PR names the rules it touched. A reviewer who finds one broken cites its id.

## Parts

**V-1. A part is a component at its third use.** With two uses, copy it and wait. A
component that grows a flag or a branch per caller is the wrong abstraction: split it back
into copies. *Review.*

## Words on the page

**V-9. What wasn't read says so.**
- The view writes "unread" or "not reported", with why where it knows why.
- It never writes 0, idle or "clean" for something nobody read, and never makes a claim
  about it, such as "no upstream" (R5).
- An age goes with a read that can be old: "as of 4 min ago".

*Tested by the page-tests on the made-up machine.*

**V-10. Wire, reserve, never placeholder.** A part waiting for a field the server doesn't
serve stays hidden live. It shows on `?demo=1` only where the spec draws it. *Review.*

**V-11. One threshold, one place.** A line such as the account's amber at 90 lives in one
function, and every gauge and card reads it. *Review.*

**V-12. Made-up names only.** Fixtures, tickets and the reference use `acme`,
`box`, `hub` and `builder-2`, never a real repo, person or machine (R7). *Checked by the
repo guard.*

## Style

**V-13. A component's CSS styles `.<name>` and what's inside it, and nothing else.**
- It reads semantic tokens and its own hooks, `--<name>-*`.
- Its internal values are `--_*`.
- Where it sits on the page is the page frame's job, not the component's.
- Class names read: no `.ac`, `.b` or `.c1`.
- Astro's scoped `<style>` is not used for anything drawn on a poll. Its hash never reaches
  markup drawn in the browser.

**V-14. Tokens in three tiers.**
- **Primitive:** written once, in the tokens.
- **Semantic:** surface, ink, line, ok, attn, bad, the spacing and type steps. Redefined for
  dark, and `[data-theme]` works on any element.
- **Component:** hooks in the component's own CSS.
- A component never reads a primitive.
- Team hues are categorical slots (`--cat-1…`).
- Plain custom properties, not DTCG files.

*Checked: L-7 for colour.*

**V-15. No raw size.** Spacing, type and radius come from the tokens.

**V-17. The board is one canvas.**
- It responds to no screen width: a bigger screen zooms it, and a phone shows it smaller.
- Every team sits on one row, so agents at one level sit at one height (#489).
- Text scales with it, like a picture.
- Only the side panel, Home, the List and Chat use the extra width.

*Tested by the journeys and parity.*

## Accessibility

**V-19. A show-and-hide is a disclosure:** a `button` with `aria-expanded` and
`aria-controls`. ≡ is a disclosure. `role="menu"` is only for a real menu with arrow keys.
*Review.*

**V-20. A popover uses the native `popover` attribute** and `popovertarget`, and has an
accessible name. *Review.*

**V-21. A condition strip is `role="status"`,** present at load. Its text changes only when
the meaning changes, never on every poll. *Review.*

**V-22. The harness's floors hold:** contrast, touch targets, the keyboard and the font
floor. axe runs in the page-tests, with WCAG 2.2 AA written as a list.
*Tested; axe in the page-tests is ratcheted (G-561).*

axe (axe-core, pinned in `e2e/package.json`) is run by Playwright from outside the page, so
the policy is untouched. `task page-tests` scans the checker's states (the project and the
home, phone and PC, light and dark, and the project at 2560, light: #3564) for the WCAG 2.0, 2.1 and 2.2 A and AA rules and counts
the violations per state and rule against `e2e/page/axe-baseline.json`. A new violation, or
a rule new to a state, fails and names the node. A count that went down and wasn't written
down fails too, with the command: `node page/run.mjs --lower-axe`. `--grow-axe` writes the
baseline as found, for a person who means to let it grow (V-25). A page-test case adds a
button with no name and holds that it is found, by name.

The list below is WCAG 2.2 AA. **axe** is a criterion axe's rules check, in part or whole:
they find what a machine can, and a pass is not the criterion met. **harness** is the
design's checker. **review** is nothing but the person reading the PR. Not applicable means
the view has no such part today.

| Criterion | Held by |
|---|---|
| 1.1.1 Non-text content | axe |
| 1.2.1 to 1.2.5 Time-based media | not applicable |
| 1.3.1 Info and relationships | axe, review |
| 1.3.2 Meaningful sequence | review |
| 1.3.3 Sensory characteristics | review |
| 1.3.4 Orientation | review |
| 1.3.5 Identify input purpose | axe |
| 1.4.1 Use of colour | review |
| 1.4.2 Audio control | not applicable |
| 1.4.3 Contrast (minimum) | harness, axe |
| 1.4.4 Resize text | review |
| 1.4.5 Images of text | review |
| 1.4.10 Reflow | review (parity at 390) |
| 1.4.11 Non-text contrast | review |
| 1.4.12 Text spacing | review |
| 1.4.13 Content on hover or focus | review |
| 2.1.1 Keyboard | harness |
| 2.1.2 No keyboard trap | review |
| 2.1.4 Character key shortcuts | review |
| 2.2.1 Timing adjustable, 2.2.2 Pause, stop, hide | review |
| 2.3.1 Three flashes | review |
| 2.4.1 Bypass blocks | axe |
| 2.4.2 Page titled | axe |
| 2.4.3 Focus order | review |
| 2.4.4 Link purpose (in context) | axe, review |
| 2.4.5 Multiple ways | not applicable |
| 2.4.6 Headings and labels | axe, review |
| 2.4.7 Focus visible | review |
| 2.4.11 Focus not obscured (minimum) | review |
| 2.5.1 Pointer gestures | review |
| 2.5.2 Pointer cancellation | review |
| 2.5.3 Label in name | review |
| 2.5.4 Motion actuation | not applicable |
| 2.5.7 Dragging movements | review |
| 2.5.8 Target size (minimum) | harness (44 px), axe |
| 3.1.1 Language of page | axe |
| 3.1.2 Language of parts | review |
| 3.2.1 On focus, 3.2.2 On input | review |
| 3.2.3 Consistent navigation, 3.2.4 Consistent identification | review |
| 3.2.6 Consistent help | not applicable |
| 3.3.1 Error identification, 3.3.2 Labels or instructions | axe, review |
| 3.3.3 Error suggestion, 3.3.4 Error prevention | not applicable |
| 3.3.7 Redundant entry, 3.3.8 Accessible authentication | not applicable |
| 4.1.2 Name, role, value | axe |
| 4.1.3 Status messages | review (V-21) |

Today's baseline is two rules on the project page, in every size and theme:
`aria-allowed-attr` and `nested-interactive`, one node each. They go down by a fix, and the
count with them.

## The page's policy

The view is served under `'self'` and nothing else.
- Markup is written only by `put()`, and taken as it is only by
  `raw()` (L-10).
- No inline handlers and no style attributes. Styles go through the CSSOM: `data-css` (L-20).
- Nothing loads from another site (L-21), and every path is relative (L-22).
- A link to another site has no opener and no referrer (L-9).
- No `client:` directive, no `define:vars` and no framework island: each writes inline
  script or style.
- No React, Preact, Svelte, Solid or Tailwind. *Review.*

## Size, types and the gate

**V-23. No file over 300 lines:** `.ts`, `.css`, `.astro`, counted as physical
lines.
- A split is by part, not by where the 300th line falls: a file named `-parts` or `-lines`
  is a sign the knife went in the wrong place.
- `types.ts` and `demo-world.ts` stay over by name. One mirrors `api.go` field for field,
  and the other is the reference's generator, held line for line.

*Checked for TypeScript in `lib` and `source` (L-13).*

**V-24. No `any`, and the type check is never switched off.** *L-23 is checked.*

**V-25. A new rule lands as a ratchet.**
- The gate keeps a committed count per rule and file.
- A new finding fails.
- A count that went down and wasn't written down fails, with the command that lowers it.
- Growth needs a flag a person types.
- Rules go in `check-layers.mjs`, each with its `--self` case. Not ESLint, which can't see
  markup in template strings, and not dependency-cruiser, which skips `.astro`.

## Holding the picture

- `task parity` holds the page to the reference at 0 differences, at every size and in both
  themes. The designer signs off any change to the reference.
- Every click a ticket lists has a journey in `e2e/journeys/`, at 1512 and 390.
- Every state a ticket lists has a page-test on the made-up machine (`e2e/page/machine.mjs`).
- A split changes no behaviour, and parity stays at 0.
- Before a spec or a view PR is called done, it is looked at in 390, 1512, 1920 and 2560.
