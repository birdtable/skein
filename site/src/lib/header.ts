// The top bar: the status summary, live or replay, the fleet's heartbeat, the phase. The approved
// design's code (site/test/reference/view.html), as a module.

import { A, RAWSNAP, RUNNING, phaseAt } from './world'
import { H, liveEnd, visible } from './common'
import { $ } from './els'
import { joinM, markup, ur } from './html'
import { put } from './dom'
import { V, filter } from './state'
import { mwhen } from './time'
import { allPast } from './limits'

export function summary() {
    const vis = A.filter(visible),
        run = vis.filter((a?: any) => RUNNING.has(a.s)).length,
        // every account past its line needs you too, once
        w = vis.filter((a?: any) => a.s === 'waiting').length + (allPast() && !V.past ? 1 : 0),
        c = vis.filter((a?: any) => a.s === 'crashed').length
    $('sum1').textContent = `${run} running`
    const parts: any = []
    if (w) parts.push(markup`<span class="w">${w} needs you</span>`)
    if (c) parts.push(markup`<span class="c">${c} failed</span>`)
    put(
        $('sum2'),
        markup`${joinM(parts, ' · ') || 'nothing needs you'}${filter.size ? ' · filtered' : ''}`,
    )
    $('sumbtn').setAttribute(
        'aria-label',
        `${run} running, ${w} need you, ${c} failed. Open the overview.`,
    )
    $('edgecount').textContent = w + c ? String(w + c) : ''
}
/** The phase at the window's end: the example data's, or, reading a machine, the snapshot's
 *  (paused inside a pause), or null when it names none. */
export function phaseNow(): string | null {
    const ph = phaseAt(liveEnd())
    return V.demo || ph === 'paused' ? ph : (RAWSNAP?.phase?.name ?? null)
}
// how long ago an instant was, in the header's words: "3 min ago", "2 h ago"; under a minute
// isn't news, so it's nothing
const agoOf = (at: string): string => {
    const s = Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000))
    return s < 60
        ? ''
        : s < 3600
          ? `${Math.round(s / 60)} min ago`
          : `${Math.round(s / 3600)} h ago`
}
/** The phase as the page writes it in a line: the dash when none was read. */
export const phaseWord = (): string => phaseNow() ?? '—'
export function header() {
    summary()
    const lb = $('livebox')
    lb.classList.toggle('past', V.past)
    $('livelbl').textContent = V.past ? `replay ${mwhen(V.scrubM)}` : 'live'
    const tot = Array.from({ length: 30 }, (_?: any, i?: any) =>
            A.reduce((s?: any, a?: any) => s + (H(a)[i] || 0), 0),
        ),
        m = Math.max(10, ...tot)
    $('fleetbeat').setAttribute(
        'points',
        tot
            .map(
                (v?: any, i?: any) =>
                    `${(i * (110 / 29)).toFixed(1)},${(22 - (v / m) * 20).toFixed(1)}`,
            )
            .join(' '),
    )
    // the home's top bar writes its own line where the phase was
    const ph = $('phase')
    if (!ph) return
    const read = phaseNow(),
        held = !V.demo && !V.past ? RAWSNAP?.phase?.read_at : undefined
    if (read == null) put(ph, ur('the snapshot names no phase'))
    // a phase whose latest read failed is the last good one, with its age
    else {
        const ago = held ? agoOf(held) : ''
        ph.textContent = ago ? `${read} · ${ago}` : read
    }
    ph.style.color = read === 'paused' ? 'var(--slate)' : read ? 'var(--good)' : ''
}
