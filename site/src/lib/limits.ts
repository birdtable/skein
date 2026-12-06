// An account's binding limit: of its 5-hour and its weekly figure, the higher, named, with the
// time it resets. What the accounts tile, the popover and the header chip show outside the
// example data, so an account over the line says which line.

import type { Account, Home } from './types'
import { V } from './state'
import { RAWHOME } from './world'
import { dowClock, mwhen, toM } from './time'
import { arr } from './html'
import { boundWindow, type Scoped } from './scoped'

export interface Binding {
    /** The figure, a percent of the limit, or null when neither was read. */
    pct: number | null
    /** Which limit: '5 h', 'week', or a scoped window's "opus week" (scoped.ts). */
    which: '5 h' | 'week' | `${string} week`
    /** When that limit resets, as the page writes a time, or null. */
    reset: string | null
}

export function binding(a: Account): Binding {
    const s = a.sessionPct,
        w = a.weekPct
    const week = w != null && (s == null || w > s)
    if (week)
        return {
            pct: w,
            which: 'week',
            reset: toM(a.weekReset) == null ? null : dowClock(a.weekReset),
        }
    const r = toM(a.sessionReset)
    return { pct: s, which: '5 h', reset: r == null ? null : mwhen(r) }
}

/** The Accounts tile's limit: the scoped window the answer says binds, "opus week", where it
 *  was read, or binding()'s own. The popover, the chip and the strip keep binding() (#3384). */
export function tileBinding(a: Account & Scoped): Binding {
    const w = boundWindow(a)
    if (!w) return binding(a)
    return {
        pct: w.pct,
        which: `${w.name} week`,
        reset: toM(w.reset) == null ? null : dowClock(w.reset),
    }
}

/** An account's name as the page writes it: the contract's label, never an email. */
export const accountName = (a: Account): string =>
    a.name.startsWith('claude:') ? a.name : 'claude:' + a.name

/** The switch line: the example data's 90%, or the switcher's own as the home's answer has it. */
export const switchLine = (): number => (V.demo ? 90 : (RAWHOME?.switchPct ?? 90))
/** An account's binding limit in words: "week 100%" or "5 h 93%", the example data's own words otherwise. */
export const limitWords = (x: { raw?: Account; h5: number | null; wk: number | null }): string => {
    if (V.demo || !x.raw) return `${Math.max(x.h5 ?? 0, x.wk ?? 0)}% of its 5 hours`
    const b = binding(x.raw)
    return `${b.pct ?? '—'}% of its ${b.which === 'week' ? 'weekly' : '5-hour'} limit`
}

// the server's words for a machine with no switcher folder at all: calm, never a fault
const NOSWITCH = 'no account switcher on this machine'
const home = (): Home | null => RAWHOME as Home | null
const acctsUnread = () =>
    arr(home()?.unread).filter((u) => u.source === 'accounts' && u.what === 'the accounts')

/** Why the account switcher can't be read, or null: its files are there and none of its
 *  accounts' use reads (spec v48, "cswap can't be read"). Every start is refused until it
 *  reads (R4); no switcher at all is not this. */
export function cswapDown(): string | null {
    if (V.demo || !RAWHOME) return null
    const u = acctsUnread().find((x) => x.why !== NOSWITCH)
    if (!u) return null
    return arr(home()?.accounts).some((a) => a.sessionPct != null || a.weekPct != null)
        ? null
        : u.why
}

/** No switcher folder on this machine: nothing to read and nothing wrong. */
export const noSwitcher = (): boolean =>
    !V.demo && !arr(home()?.accounts).length && acctsUnread().some((u) => u.why === NOSWITCH)

/** Every account at or past the switch line on a limit, each with its binding limit's reset;
 *  null while one has room or none is read (spec v48, "every account past its line"). */
export function allPast():
    { name: string; pct: number; which: string; reset: string | null }[] | null {
    if (V.demo || !RAWHOME) return null
    const line = switchLine(),
        all = arr(home()?.accounts).map((a) => ({ name: a.name, ...binding(a) }))
    if (!all.length || all.some((b) => b.pct == null || b.pct < line)) return null
    return all.map((b) => ({ name: b.name, pct: b.pct as number, which: b.which, reset: b.reset }))
}

/** The board's words for a start an account's limit holds back, "queued: account, 14:10" (or "queued: account, Sun 1 Nov 13:59" for a later day), the
 *  reset as the plan wrote it ("queued until 14:10 today (5-hour window resets): ..."); null for any other agent (v48). */
export function limitHold(a: { limit?: boolean; queue?: string }): string | null {
    if (!a.limit) return null
    const t = /until ((?:[A-Z][a-z]{2} \d{1,2} [A-Z][a-z]{2} )?\d{1,2}:\d\d)/.exec(
        a.queue ?? '',
    )?.[1]
    return t ? `queued: account, ${t}` : 'queued: account'
}

// the switcher's files in words, as a person knows them, never their paths (the designer, #268)
const FILES: [string, string][] = [
    ['cache/usage.json', 'its usage file'],
    ['sequence.json', 'its list of accounts'],
    ['settings.json', 'its settings'],
]
/** Why the switcher can't be read, in words: "its usage file did not read: unexpected end of
 *  JSON input". */
export const cswapWords = (why: string): string => {
    const f = FILES.find(([p]) => why.startsWith(p + ': '))
    return f ? `${f[1]} did not read: ${why.slice(f[0].length + 2)}` : why
}
/** When the home's answer was read, as the page writes a time, or null. */
export const readClock = (): string | null => {
    const m = toM(home()?.at)
    return m == null ? null : mwhen(m)
}
