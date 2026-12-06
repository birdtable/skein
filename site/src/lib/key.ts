// When the Traffic key shows. The key (#tkey) names the lines the graph draws for messages, so
// it shows only beside them: with messages switched on and at least one message in the window.
// Shown over an empty window it would say there is traffic that is not there (#180 item 1).
// Its own module, importing nothing, so the page tests hold the rule without a page.

/** A message as the window reads it: the minute it was sent. */
export interface Timed {
    m: number
}

/** Whether the key shows: messages on, and a message the window holds. */
export const keyShown = <M extends Timed>(
    on: boolean,
    msgs: readonly M[],
    inWin: (m: M) => boolean,
): boolean => on && msgs.some(inWin)
