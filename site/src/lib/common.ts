// What every view reads: the window's end, the turns a minute, the words for now and then, the
// operator's and the logo's marks. The approved design's code (site/test/reference/view.html), as
// a module.

import { V } from './state'
import { NOWM, clock, mclock, mm } from './time'
import { A } from './world'
import { markup } from './html'

export const liveEnd = () => (V.past ? V.scrubM : Math.max(NOWM, mm(clock())))
// turns a minute over the 30 minutes up to T: the live samples, or the snapshot at T's in replay
/** An agent's heartbeat line, or undefined where none was read (beats() says so). */
export const beats = (a?: any): number[] | undefined => (!V.past ? a.hist : a.histPast)
/** The line for a sum over agents: an unread one adds nothing. */
export const H = (a?: any): number[] => beats(a) ?? Array(30).fill(0)
/** Turns a minute now: the last whole minute of a line, since the newest has only begun and
 *  reads 0 beside a line that is not. */
export const turnsNow = (line: number[]): number => line[line.length - 2] ?? 0
export const atT = () => (V.past ? `at ${mclock(V.scrubM)}` : 'now')
export const AtT = () => (V.past ? `At ${mclock(V.scrubM)}` : 'Now')
export const needsTitle = () => (V.past ? `Needed you at ${mclock(V.scrubM)}` : 'Needs you now')
export const visible = (a?: any) => a.g.style.display !== 'none'
export const toneVar = (t?: any) =>
    (
        ({
            good: 'var(--good)',
            attn: 'var(--attn)',
            bad: 'var(--bad)',
            action: 'var(--action)',
        }) as Record<string, any>
    )[t] || 'var(--muted)'
export const fmt = (n?: any) =>
    n >= 1000
        ? (n / 1000).toFixed(2) + 'B'
        : n >= 1
          ? n.toFixed(n >= 100 ? 0 : 1) + 'M'
          : Math.round(n * 1000) + 'k'
/** An agent's context in thousands, as the design writes it, or the dash when it was not read. */
export const ck = (a: any): string => (a.ctxU ? '—' : `${a.ctx}k`)
export const fleetRR = () => A.reduce((s?: any, a?: any) => s + a.rr, 0)
export const PERSON = (c?: any, bg?: any) =>
    markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="17" fill="${bg || 'var(--action-soft)'}" stroke="${c || 'var(--action)'}" stroke-width="3"/><use href="#person" transform="translate(0 1.2) scale(.52)" color="${c || 'var(--action)'}"/></svg>`
export const LOGO = markup`<svg viewBox="0 0 256 256" aria-hidden="true"><rect width="256" height="256" rx="56" fill="var(--logo-ground)"/><g fill="var(--logo-grey)"><path transform="translate(145 92) scale(0.42)" d="M-80 -54 L0 0 L-80 54 L-80 24 L-44 0 L-80 -24 Z"/><path transform="translate(145 164) scale(0.42)" d="M-80 -54 L0 0 L-80 54 L-80 24 L-44 0 L-80 -24 Z"/><path transform="translate(93 56) scale(0.42)" d="M-80 -54 L0 0 L-80 54 L-80 24 L-44 0 L-80 -24 Z"/></g><g fill="var(--logo-ink)"><path transform="translate(197 128) scale(0.42)" d="M-80 -54 L0 0 L-80 54 L-80 24 L-44 0 L-80 -24 Z"/><path transform="translate(93 200) scale(0.42)" d="M-80 -54 L0 0 L-80 54 L-80 24 L-44 0 L-80 -24 Z"/></g></svg>`
