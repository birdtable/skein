// The machine's heavy-job slots on the home. A held slot whose holder could not be read is a
// quiet line under the strip, never a Needs you item: whether its run stalls is unread (#396).
// A stalled one is the server's Needs you item, drawn as any other.

import { arr, joinM, markup, type Html } from './html'
import type { UnreadSlot } from './types'

export const slotsUnread = (m: { unreadSlots?: UnreadSlot[] | null }): Html | '' =>
    joinM(
        arr(m.unreadSlots).map(
            (u) =>
                markup`<p class="mn"><span class="ur" data-tip="unread|${u.why}">${u.queue} slot ${u.slot}: CPU time unread (${u.why})</span></p>`,
        ),
        '',
    )
