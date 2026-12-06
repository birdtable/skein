// What a change the source reports re-reads, and what it moves: the agents whose state changed,
// the messages that are new, every table a re-read can change. A re-read that failed keeps what
// was read before, and nothing goes back to its skeleton (load.ts has the first reads).

import type * as C from './types'
import { V, got } from './state'
import { msOf } from './time'
import { mirror, update } from './mirror'
import { A, HOME, MSG, byId, setPart } from './world'
import { ans, backoff, bump, detail, errors, logOf, newest, quiet, source, windowed } from './load'
import { serial } from './serial'

let ticks = 0
/** Reads what a change can have moved, then calls back with what it brought: the agents whose
 *  state changed, the messages that are new, and the ticker's line. */
export async function change(
    c: C.Change | null,
    done: (moved: string[], fresh: number, note: string | undefined) => void,
): Promise<void> {
    if (V.past) return
    const n = bump()
    const [home, snap, msgs, w, det] = await Promise.all([
        quiet('home', source().home()),
        HOME ? Promise.resolve(null) : quiet('snapshot', source().snapshot(null)),
        HOME
            ? Promise.resolve(null)
            : quiet('activity', source().activity(msOf(0), source().now() + 60000)),
        HOME ? Promise.resolve(null) : windowed(),
        HOME ? Promise.resolve(null) : detail(),
    ])
    if (!newest(n) || V.past) return
    ticks++
    // a re-read that failed keeps what was read before: nothing goes back to its skeleton
    ans.nowMs = source().now()
    if (home) ans.home = home
    if (snap) ans.snap = snap
    if (msgs) ans.msgs = msgs
    if (w) Object.assign(ans, w)
    // a region still waiting on its first answer takes the re-read's, without a skeleton between
    if (home) got['home'] = 'ok'
    if (msgs) got['msgs'] = 'ok'
    if (w && w.win) got['window'] = 'ok'
    const was = MSG.length
    const moved: string[] = []
    const next = mirror(ans)
    for (const n of next.A) {
        const a = byId[n.id]
        if (!a || a.life) continue
        const s = a.s
        update(a, n)
        if (a.s !== s) moved.push(a.id)
    }
    setPart(next, [
        'MSG',
        'LIVEEV',
        'MCPWIN',
        'TOKWIN',
        'SAMPLES',
        'ACCTS',
        'PROJECTS',
        'HOMENEEDS',
        'CPUSERIES',
        'MACHINE',
        'RAWHOME',
        'RAWCAP',
        'RAWSNAP',
        'ASG',
        'CARD',
        'OWNS',
        'SUBS',
        'SHELLS',
        'WF',
        'ANN',
        'PORTS',
        'ROLES',
        'MIX',
        'DUPS',
    ])
    if (det) logOf(det)
    A.forEach((a) => {
        if (a.liveS !== undefined) {
            a.liveS = a.s
            a.liveCtx = a.ctx
            a.liveSince = a.since
            a.liveAt = a.at
            a.liveStep = a.step
        }
    })
    done(moved, MSG.length - was, c?.note?.split('\n').pop())
}
export const tick = (): number => ticks

// the least time between two re-reads of a live server, whatever its events say (#153)
const GAP = 2000
/** Listens to the source's changes, one re-read at a time (serial.ts): a hidden tab reads
 *  nothing until it is shown again, and the example data reads on each of its ticks. */
export function listen(f: (c: C.Change | null) => Promise<void>): void {
    // a re-read that failed is asked again on its own, 5, 10, 20 s up to 60 s, until it reads
    // (#183): the page keeps what it had and says it is reconnecting, never waits for a click
    let stream = 'live',
        fails = 0,
        timer: ReturnType<typeof setTimeout> | undefined
    const link = (): void => {
        V.link = stream !== 'live' ? stream : fails ? 'reconnecting' : 'live'
    }
    const s: ReturnType<typeof serial<C.Change | null>> = serial(
        async (c) => {
            clearTimeout(timer)
            await f(c)
            if (V.demo || !Object.keys(errors).length) fails = 0
            else {
                timer = setTimeout(() => s.ask(null), backoff(fails))
                fails++
            }
            link()
        },
        () => (V.demo ? 0 : GAP),
        () => document.hidden,
    )
    document.addEventListener('visibilitychange', s.kick)
    source().events(s.ask, (st) => {
        stream = st
        link()
    })
}
