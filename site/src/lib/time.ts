// The page's time: minutes from 30 days before the moment it opened, as the approved design
// counts them (site/test/reference/view.html), so every window, bucket and label is the
// design's arithmetic. setNow() fixes the origin from the source's clock; clock() is the
// source's time now, which moves on while the page is open.

export const DAY = 1440
export const NOWM = 30 * DAY
export let NOWDATE = new Date(0)
export let TODAY0 = NOWM
let nowOf: () => number = () => Date.now()

/** Fixes minute NOWM at the source's now, and the clock to the source's. */
export function setNow(now: number, clockOf: () => number): void {
    NOWDATE = new Date(now)
    TODAY0 = NOWM - (NOWDATE.getHours() * 60 + NOWDATE.getMinutes())
    nowOf = clockOf
}
export const nowMs = (): number => nowOf()
/** The time now as HH:MM. */
export const clock = (): string => new Date(nowOf()).toTimeString().slice(0, 5)

export const p2 = (n: number): string => String(n).padStart(2, '0')
export const dateOf = (m: number): Date => new Date(NOWDATE.getTime() + (m - NOWM) * 60000)
export const mclock = (m: number): string => {
    const d = dateOf(m)
    return `${p2(d.getHours())}:${p2(d.getMinutes())}`
}
export const DOW = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
export const MON = [
    'Jan',
    'Feb',
    'Mar',
    'Apr',
    'May',
    'Jun',
    'Jul',
    'Aug',
    'Sep',
    'Oct',
    'Nov',
    'Dec',
]
export const dayStart = (m: number): number => TODAY0 + Math.floor((m - TODAY0) / DAY) * DAY
export const isToday = (m: number): boolean => dayStart(m) === TODAY0
export const mday = (m: number): string => {
    const d = dateOf(m)
    return `${DOW[d.getDay()]} ${d.getDate()} ${MON[d.getMonth()]}`
}
export const mdate = (m: number): string => {
    const d = dateOf(m)
    return `${d.getDate()} ${MON[d.getMonth()]}`
}
export const mwhen = (m: number): string => (isToday(m) ? mclock(m) : `${mdate(m)} ${mclock(m)}`)
/** Today's HH:MM as a minute. */
export const mm = (s: string): number => {
    const [h, mi] = s.split(':').map(Number)
    return TODAY0 + (h ?? 0) * 60 + (mi ?? 0)
}
// Go's zero time, which a server sends for a time nothing set (the year 1)
const GOZERO = Date.parse('0001-01-01T00:00:00Z')
/** A contract time (RFC 3339) as epoch milliseconds, or null for one missing, unreadable, Go's
 *  zero time or the epoch's: none of them is a time anything happened. */
export const msAt = (t: string | null | undefined): number | null => {
    if (t == null) return null
    const ms = Date.parse(t)
    return Number.isFinite(ms) && ms > GOZERO && ms !== 0 ? ms : null
}
/** A contract time (RFC 3339) as a minute, or null. */
export const toM = (t: string | null | undefined): number | null => {
    const ms = msAt(t)
    return ms == null ? null : Math.round((ms - NOWDATE.getTime()) / 60000) + NOWM
}
/** A contract time as HH:MM, or none when it is no time (toM). */
export const clockAt = <T>(t: string | null | undefined, none: T): string | T => {
    const m = toM(t)
    return m == null ? none : mclock(m)
}
/** A minute as a contract time. */
export const isoOf = (m: number): string =>
    new Date(NOWDATE.getTime() + (m - NOWM) * 60000).toISOString()
/** A minute as epoch milliseconds, for the source. */
export const msOf = (m: number): number => NOWDATE.getTime() + (m - NOWM) * 60000
/** The weekday and time of a contract time: "Tue 02:00". */
export const dowClock = (t: string | null): string => {
    const ms = msAt(t)
    if (ms == null) return '—'
    const d = new Date(ms)
    return `${DOW[d.getDay()]} ${p2(d.getHours())}:${p2(d.getMinutes())}`
}
/** The minute of now on the source's clock. */
export const nowMin = (): number => {
    const d = new Date(nowOf())
    return TODAY0 + d.getHours() * 60 + d.getMinutes()
}
export const fmtDur = (w: number): string =>
    w >= DAY
        ? `${(w / DAY).toFixed(w % DAY ? 1 : 0)} d`
        : w >= 60
          ? `${(w / 60).toFixed(w % 60 ? 1 : 0)} h`
          : `${Math.round(w)} min`
