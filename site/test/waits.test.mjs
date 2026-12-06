// Every reason a guard queues a start with reads in the List's few words (spec #list-group, the
// designer), in the guard's own words as internal/domain/guard writes them: a refusal the test
// machine cannot reach, memory and the phase, is held here.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { waitWords } from '../src/lib/waits.ts'

test("each guard's reason reads short", () => {
    const cases = [
        ["queued: team shop's share 0.5 of cap 4 is 2, and 2 run", "shop's share, 2 of 2"],
        ['waiting for room: platform has 1 of its share of 1 in use', "platform's share, 1 of 1"],
        ['cap 4 reached (4 running)', 'the cap, 4 of 4'],
        ['queued: the cap: 12 of 12 running', 'the cap, 12 of 12'],
        ['kind builder runs 2 of its max 2', "builder's max, 2 of 2"],
        ['machine cap 6 reached (acme 4, shop 2)', "the machine's cap of 6"],
        ['behind builder-2, which does not fit yet (no backfill)', 'behind builder-2'],
        ['phase paused allows no builder', 'phase paused'],
        ['phase paused (operator, 2026-10-21) allows no builder', 'phase paused'],
        [
            'memory: 1.2 GB short of the 4.0 GB floor (2.8 GB available, 0 MB taken by this round, this start 1.5 GB)',
            'memory, 2.8 GB free',
        ],
        ['memory: pressure is warn, and machine.toml refuses at warn', 'memory pressure, warn'],
        ['memory: swap in use is 2.1 GB, above swap_used 1 GB', 'swap, 2.1 GB in use'],
    ]
    for (const [why, want] of cases) assert.equal(waitWords(why), want, why)
})

test('a reason none knows is said as it is, and none is no room yet', () => {
    assert.equal(waitWords('queued: something new'), 'something new')
    assert.equal(waitWords(''), 'no room yet')
    assert.equal(waitWords(undefined), 'no room yet')
})
