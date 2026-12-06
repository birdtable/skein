// Which state a region of the page is in, from the request it waits for (state.ts's got): its
// skeleton while pending, the 10-second note, the error with a retry, or its values. A route
// the server does not serve is no error, and no note either: the region draws what it has
// from the answers that are served: wire what is served, reserve room for the rest, and never
// draw a placeholder.

import type { Html } from './html'
import { ASKS, V, got } from './state'
import { failed, skeleton, waiting } from './skeleton'

/** The answer is in. */
export const ready = (what: string): boolean => V.demo || got[what] === 'ok'
/** The server does not serve that route: the reason, or null. */
export function unserved(what: string): string | null {
    const g = got[what]
    return g && /^404\b[^]*not a route of the view's contract/.test(g)
        ? `${ASKS[what] ?? what} is not served (G-121)`
        : null
}
/** The region's content once its request is in, else its skeleton, note or error; for a route
 *  not served, the content, drawn from what is served. */
export function region(what: string, content: Html, kind = what): Html {
    if (ready(what) || unserved(what)) return content
    const g = got[what]
    if (g === 'slow') return waiting(ASKS[what] ?? what)
    if (g && g !== 'pending') return failed(ASKS[what] ?? what, g, what)
    return skeleton(kind)
}
/** A request no longer pending: in, failed, or a route not served. */
export const settled = (what: string): boolean => {
    const g = got[what]
    return V.demo || (!!g && g !== 'pending' && g !== 'slow')
}
