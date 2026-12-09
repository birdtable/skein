// The machine's heavy-job slots on the home. A held slot whose holder could not be read is a
// line in the machine tile, never a Needs you item: whether its run stalls is unread (#396).
// Slots not read at all are one line in their place, never silence (V-9). A stalled one is the
// server's Needs you item, drawn as any other. The reason is in the words, never only a tip,
// which a phone never shows.

import { arr, markup, type Html } from './html'
import type { Unread, UnreadSlot } from './types'

const line = (what: string, why: string): Html =>
    markup`<span class="mnl">${what} <span class="ur">unread</span> (${why})</span>`

export const slotsUnread = (
    m: { unreadSlots?: UnreadSlot[] | null },
    unread?: readonly Unread[] | null,
): Html[] => {
    const all = arr(unread).find((u) => u.what === 'the job slots')
    if (all) return [line('heavy-job slots:', all.why)]
    return arr(m.unreadSlots).map((u) => line(`${u.queue} slot ${u.slot}: CPU time`, u.why))
}
