// The page reading a machine, region by region: what each request of the first view's redraws
// when it comes in after the page's own answer, the 10-second note and the error of a request
// still out, its Retry, and the planner's profile. The example data comes in all at once and
// never comes here.

import { $, put } from './dom'
import { markup } from './html'
import { ASKS, V, got } from './state'
import { applyLate, capacityFor, onLate, rebuilt, retry } from './load'
import { settled, unserved } from './regions'
import { failed, waiting } from './skeleton'

export interface Redraws {
    /** Everything a new world moves: the graph, the track, the panel. */
    world: () => void
    /** The panel and the list. */
    panels: () => void
    /** The header's account chip and its popover. */
    accounts: () => void
    /** The home, from its answers. */
    home: () => void
}

/** The request the page waits for before it draws anything but its skeleton. */
export const anchor = (): string => (V.project ? 'snapshot' : 'home')

// the time track keeps its skeleton until the timeline is in, and says why when it is slow or
// failed; a timeline not served is said nowhere
function track(): void {
    const t = $('track'),
        note = $('tracknote')
    t.classList.toggle('sk-track', !settled('timeline'))
    const g = got['timeline']
    note.hidden = !!unserved('timeline') || !(g === 'slow' || (g && g !== 'ok' && g !== 'pending'))
    if (note.hidden) return
    put(
        note,
        g === 'slow'
            ? waiting(ASKS['timeline'] ?? '')
            : failed(ASKS['timeline'] ?? '', g ?? '', 'timeline'),
    )
}

// the page's own answer still out after 10 s, or failed: said where its skeleton is
function stalled(): void {
    const what = anchor(),
        g = got[what]
    const box = !V.project ? $('home') : $('ibody')
    const slot = box.querySelector('.skslot') ?? document.createElement('div')
    slot.className = 'skslot'
    put(
        slot,
        g === 'slow' ? waiting(ASKS[what] ?? what) : failed(ASKS[what] ?? what, g ?? '', what),
    )
    box.prepend(slot)
}

/** The page's own answer did not come: its error and Retry where the page would be. */
export function failedFirst(): void {
    const what = anchor()
    $('graph').hidden = true
    $('list').hidden = true
    $('home').hidden = false
    put(
        $('home'),
        markup`<div class="hwrap">${failed(ASKS[what] ?? what, got[what] ?? '', what)}</div>`,
    )
}

let started = false
const queued: string[] = []
// the page's own answer failed at first: the start waits here for a retry to bring it in
let landed: (() => void) | null = null
/** Resolves once the page's own answer, which failed at first, comes in from a retry, so the
 *  start goes on and draws it: the error it showed is never the page's last word (#4706). */
export const anchored = (): Promise<void> => new Promise((r) => (landed = r))
/** The first view is drawn: what came in while it was being drawn is applied now. */
export function go(): void {
    started = true
    for (const w of queued.splice(0)) late(w)
}
let late: (what: string) => void = () => {}

/** Wires the page for answers that come in after its first view. */
export function wire(r: Redraws): void {
    late = (what) => {
        if (what === 'timeline') {
            if (got['timeline'] === 'ok') {
                rebuilt()
                r.world()
            }
            return track()
        }
        if (got[what] === 'ok') applyLate(what)
        if (what === 'home') r.accounts()
        if (!V.project) r.home()
        else r.panels()
    }
    onLate((what) => {
        if (started) late(what)
        else if (what === anchor() && got[what] === 'ok' && landed) {
            const go = landed
            landed = null
            go()
        } else if (what === anchor()) stalled()
        // the registry's names are the home's first view while its own answer reads (v48)
        else if (what === 'registry' && !V.project) r.home()
        else queued.push(what)
    })
    document.addEventListener('click', (e) => {
        const b = (e.target as Element | null)?.closest<HTMLElement>('[data-retry]')
        if (!b) return
        const what = b.dataset['retry'] ?? ''
        // the page's own answer is the page: reading it again is starting again
        if (what === anchor() && !started) location.reload()
        else retry(what)
    })
    document.addEventListener('change', (e) => {
        const s = e.target as HTMLSelectElement | null
        if (s && s.matches('[data-profile]')) capacityFor(s.value)
    })
}

/** Draws what the first view has of each request still out. */
export function regions(): void {
    if (V.project) track()
}
