// The legend: what every mark, line and pip means. The approved design's code
// (site/test/reference/view.html), as a module.

import { markup } from './html'
import { put } from './dom'
import { $ } from './els'
import { ORDER, ST } from './world'
import { icon } from './marks'
import { PERSON } from './common'
import { OUTICON } from './bg'
import { DISC } from './overview'

export function init(): void {
    ;(function legend() {
        const li = (svg?: any, t?: any) => markup`<div class="li">${svg}<span>${t}</span></div>`
        const line = (st?: any) =>
            markup`<svg viewBox="0 0 48 48" aria-hidden="true"><path d="M2 24 H46" ${st}/></svg>`
        const badge = (t?: any, c?: any) =>
            markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="11" fill="var(--surface)" stroke="${c}" stroke-width="2.5"/><text y="5" text-anchor="middle" font-size="14" font-weight="700" font-family="var(--mono)" fill="${c}">${t}</text></svg>`
        put(
            $('helpbody'),
            markup`${markup`<div class="lgcols">
      <section class="lgs"><h3>Agent states: a mark and a word</h3>${ORDER.map((s?: any) => li(icon(s), markup`<b>${ST[s].w}</b> <em>${ST[s].says}</em>`))}
        ${li(markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="10" fill="var(--ink)" stroke="var(--surface)" stroke-width="2" stroke-dasharray="4 3"/></svg>`, markup`<b>small and dashed</b> <em>a throwaway agent: a scout, reviewer or researcher with a stop time</em>`)}</section>
      <section class="lgs"><h3>Lines</h3>${li(line(markup`stroke="var(--grey)" stroke-opacity=".6" stroke-width="3"`), markup`<b>reports to</b> <em>square-cornered, down the tree</em>`)}${li(line(markup`stroke="var(--grey)" stroke-opacity=".6" stroke-width="3" stroke-dasharray="5 5"`), markup`<b>started by</b> <em>a throwaway agent</em>`)}${li(line(markup`stroke="var(--action)" stroke-width="5" opacity=".75"`), markup`<b>messages</b> <em>with Traffic on, or around a focused agent; wider is more; arrows show who sent</em>`)}${li(line(markup`stroke="var(--action)" stroke-width="4" stroke-dasharray="8 5"`), markup`<b>sideways</b> <em>a message that skipped the lead (↔)</em>`)}${li(line(markup`stroke="var(--slate)" stroke-width="4" stroke-dasharray="4 4"`), markup`<b>outside</b> <em>a message with a session outside the fleet</em>`)}
        <h3>Focus</h3><p class="note">Select an agent: it, its chain to the hub, its reports, what it started and everyone it talked with in the window stay strong; the rest is muted, never hidden. Esc or empty canvas clears it.</p></section>
      <section class="lgs"><h3>Badges</h3>${li(badge('!', 'var(--attn)'), markup`<b>!</b> <em>waiting on you</em>`)}${li(badge('z', 'var(--slate)'), markup`<b>z</b> <em>asleep: closed after an idle stand-down, a note wakes it</em>`)}${li(badge('↓', 'var(--attn)'), markup`<b>↓</b> <em>standing down</em>`)}</section>
      <section class="lgs"><h3>Operator and outside</h3>${li(PERSON(), markup`<b>operator · you</b> <em>the one human. The amber number is how many agents wait on you; tap it for the list.</em>`)}${li(OUTICON, markup`<b>outside the fleet</b> <em>a session not in the roster, or an agent of another skein project (named “project · agent”)</em>`)}
        <h3>Moving around</h3><p class="note">Drag to pan. Pinch, scroll or use the zoom buttons. Double-tap a team to zoom in. Fit shows the whole fleet and every agent's state, the same on every screen, and zooming changes only the size. Hover an agent for its full name, what it is doing and its last message, and a box's “not running” line for who isn't.</p></section>
      </div>${DISC()}`}`,
        )
    })()
}
