// The page's time (src/lib/time.ts): minutes from 30 days before the page opened, as the
// approved design counts them, and the words it writes for them.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
    NOWM,
    DAY,
    TODAY0,
    setNow,
    mclock,
    mwhen,
    mday,
    fmtDur,
    toM,
    isoOf,
    dowClock,
    msAt,
    clockAt,
    dayStart,
} from '../src/lib/time.ts'
import { esc, UNREAD } from '../src/lib/format.ts'

const now = new Date(2026, 9, 21, 13, 4, 0).getTime()
setNow(now, () => now)

test('minute NOWM is the moment the page opened, and today starts at its midnight', async () => {
    const t = await import('../src/lib/time.ts')
    assert.equal(mclock(NOWM), '13:04')
    assert.equal(t.TODAY0, NOWM - (13 * 60 + 4))
    assert.equal(dayStart(NOWM), t.TODAY0)
    void TODAY0
})

test('a time is the clock today and has its date on any other day', () => {
    assert.equal(mwhen(NOWM - 30), '12:34')
    assert.equal(mwhen(NOWM - DAY), '20 Oct 13:04')
    assert.equal(mday(NOWM), 'Wed 21 Oct')
})

test('a contract time and a minute are the same moment both ways', () => {
    for (const m of [0, NOWM, NOWM - 12345, NOWM + 60]) assert.equal(toM(isoOf(m)), m)
    assert.equal(toM(null), null)
    assert.equal(toM('not a time'), null)
    assert.equal(dowClock(new Date(2026, 9, 27, 2, 0).toISOString()), 'Tue 02:00')
    assert.equal(dowClock(null), UNREAD)
})

// Go's zero time, sent for a need nothing timed, was drawn as "1 Jan 00:17" on the home
test('a zero, epoch or absent contract time is no time, and is written as the dash', () => {
    for (const t of ['0001-01-01T00:00:00Z', '1970-01-01T00:00:00Z', '', null, undefined]) {
        assert.equal(msAt(t), null, String(t))
        assert.equal(toM(t), null, String(t))
        assert.equal(clockAt(t, UNREAD), UNREAD, String(t))
        assert.equal(dowClock(t ?? null), UNREAD, String(t))
    }
    assert.equal(clockAt(isoOf(NOWM), UNREAD), '13:04')
})

test('durations in minutes, hours and days, as the design writes them', () => {
    assert.equal(fmtDur(5), '5 min')
    assert.equal(fmtDur(90), '1.5 h')
    assert.equal(fmtDur(120), '2 h')
    assert.equal(fmtDur(DAY * 7), '7 d')
})

test('escaping takes every character that means markup', () => {
    assert.equal(
        esc(`<a href="x" title='y'>&\``),
        '&#60;a href=&#34;x&#34; title=&#39;y&#39;&#62;&#38;&#96;',
    )
    assert.equal(esc(null), '')
})
