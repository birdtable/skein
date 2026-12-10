# acme, 20 Oct 18:00 +00:00 to 21 Oct 07:30 +00:00

## Decided

- 02:10 builder-2: answered by shop-lead: builder-2|ask|2026-10-21T01:30:00Z

## Open questions

- 03:00 builder-3: builder-3 asks which schema to keep (--decides builder-3|ask|2026-10-21T03:00:00Z)

## Needs you: 1 item, about 2 minutes

- builder-2 waiting on permission for 42m: permission prompt (2 min)

## What E2E proved

proven 3, waiting for E2E 1 (1 min), failed E2E 1

- proven shop#41 at 3f2a9c1: checkout, 14 steps (e2e, docs/runs/shop/2026-10-21.md:1)
- proven shop#40 at 1a2b3c4: checkout, 14 steps (e2e, docs/runs/shop/2026-10-20.md:2)
- proven shop#43 at 77aa001: search, 9 steps (e2e, a message from e2e to shop-lead)
- failed E2E shop#42 at 9c1d044: the cart total is off by the tax (e2e, a message from e2e to shop-lead)
- waiting for E2E shop#44: needs the staging seed (e2e, docs/runs/shop/2026-10-21.md:2)

## Failures

- 01:10 e2e: failed E2E shop#42: the cart total is off by the tax (10 min)
- 00:40 builder-3: a turn failed: rate_limit
- builder-3: stopped unexpectedly: no clean stand-down since its last start

## Stalls

- 02:40 shop-lead: stalled: an instruction from hub, then no tool step and no message, told hub
- 03:30 shop-lead: stalled: an instruction from hub, then no tool step and no message, told hub
- 04:30 shop-lead: stalled: an instruction from hub, then no tool step and no message, told hub
- 06:48 builder-2: still waiting on permission for 42m: permission prompt

## Stall notices answered

- hub: 3 notices, 2 answered, 1 "not blocked", 1 reply unread

## Guard refusals

- gate, builder-2: 2 refusals, last at 01:25: skein gate: the phase is paused (ruling 12)

## Blocked on a person

- phase night, config 9c1d044e7f21: 2 questions, 6 min, 1 with no end yet, unread

## Restarts

- 02:10 builder-2, resume: config 3f2a9c1 → 9c1d044 (context (restart, resume))

## The night in numbers

| agent | restarts | limits hit | failed turns | runtime |
|---|---|---|---|---|
| hub | unread | unread | unread | unread |
| shop-lead | unread | unread | unread | unread |
| builder-2 | unread | unread | unread | unread |
| builder-3 | unread | unread | unread | unread |
| e2e | unread | unread | unread | unread |
| fleet | unread | unread | unread | unread |
- tokens by kind: none in the span
- databases at the night's start and end: unread
- runtime version: unread

## Dialogs

Unread: the events were not read whole.

## Notes held

- builder-2: 2 notes waiting since 21 Oct 06:40 +00:00, overdue
- builder-3: events not yet taken in, the latest at 21 Oct 07:25 +00:00

Starts past the limit: 1

## Tokens and RAM per role

| role | agents | input | output | cache read | cache write | RAM peak |
|---|---|---|---|---|---|---|
| lead | hub, shop-lead | 0 | 0 | 0 | 0 | unread |
| builder | builder-2, builder-3 | 0 | 0 | 0 | 0 | unread |
| e2e | e2e | 150 | 60 | 50,000 | 500 | 600 MiB |

## Sessions and wakes per agent

| agent | sessions | notes | wakes | notes per wake |
|---|---|---|---|---|
| hub | 0 | 0 | 0 | - |
| shop-lead | 0 | 0 | 0 | - |
| builder-2 | 0 | 0 | 0 | - |
| builder-3 | 0 | 0 | 0 | - |
| e2e | 1 | 0 | 0 | - |

0 notes woke 0 times: 0 wakes saved against one wake per note.

## Queue waits

- builder-3 queued at 03:00, started after 25m: cap 6 reached
- e2e queued at 04:00, still queued: the heavy-test slot is held by builder-2

## Not read

- 1 event torn, skipped
