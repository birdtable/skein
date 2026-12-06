// Which agents the graph draws as birds, at the moment the page shows.

import { V } from './state'
import { NOWM } from './time'
import { A, HUBID, STEWID, stateAt, type Ag } from './world'

// an agent that isn't running is a line in its team's box, not a bird (v15); a lead, the hub
// and the steward are always drawn
const OFF = new Set(['exited', 'queued', 'paused', 'notstarted', 'done'])
export const offIn = (a: Ag, s: string | null): boolean =>
    s !== null && OFF.has(s) && a.role !== 'lead' && !a.big && a.id !== HUBID && a.id !== STEWID
// its state at the moment shown: then, from its history; live, what it last reported, where
// that is newer than its history (showAt), so a rebuild draws what the page already shows
export const stateNow = (a: any, m: number = V.past ? V.scrubM : NOWM): string | null =>
    V.past ? stateAt(a, m) : a.life || a.liveS == null ? stateAt(a, NOWM) : a.liveS
export const present = (a: Ag): boolean => {
    const s = stateNow(a)
    return s !== null && !offIn(a, s)
}
export const presentKey = (): string =>
    A.filter(present)
        .map((a) => a.id)
        .join()
