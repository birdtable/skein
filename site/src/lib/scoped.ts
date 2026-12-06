// An account's model-scoped weekly windows, as the view's contract serves them (#3383): each by
// the name the switcher gives it, its share and reset null where unread, never 0. Which window
// binds is the server's to say (binds, #3386, not served); the page never works it out, so
// until it is served the tile draws what it drew before (wire, reserve, never placeholder).
// types.ts is at its line limit, so these fields live here, optional on any Account. It imports
// no module of the page's, so the mirror reads it without the page's state.

import type { Account } from './types'

export interface ScopedWindow {
    /** The window's name as the switcher gives it, a label, never lowercased here. */
    name: string
    /** The share used, a float the page rounds, or null when unread. */
    pct: number | null
    /** When the window resets, RFC 3339, or null when unread. */
    reset: string | null
}
export interface Scoped {
    /** Every scoped window, in the switcher's order; [] where the account holds none. */
    scoped?: ScopedWindow[]
    /** Why the scoped list could not be read, null where it was. */
    scopedUnread?: string | null
    /** The name of the window that binds; absent until #3386 serves it. */
    binds?: string | null
}

/** The window binds names, where it was read; null otherwise, so a share nobody read never draws. */
export function boundWindow(a: Account & Scoped): ScopedWindow | null {
    const w = a.binds ? a.scoped?.find((x) => x.name === a.binds) : undefined
    return w && w.pct != null ? w : null
}
