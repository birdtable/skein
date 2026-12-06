// The page while it reads: each region drawn in its final boxes with shimmer bars where its
// values go, so nothing moves when they arrive. The approved design's skeletons (site/test/
// reference/view.html, ?slow=1), as a module; make parity holds them to it. A region still
// waiting after 10 s says which request it waits for, and one that failed says why, with a retry.

import { markup, type Html } from './html'
import { V } from './state'

/** A shimmer bar of a width, as tall as the text it stands for. */
export const bar = (w: number): Html =>
    markup`<span class="sk" data-css="width:${w}px">&nbsp;</span>`
const row = (ws: number[]): Html =>
    markup`<tr class="trow sk-row">${ws.map((w) => markup`<td>${bar(w)}</td>`)}</tr>`

const tile = (l: number, v: number, n: number): Html =>
    markup`<div class="mtile"><span class="ml">${bar(l)}</span><span class="mv"><b>${bar(v)}</b></span><span class="meter sk-meter"><i></i></span><span class="mn">${bar(n)}</span></div>`
const strip = (): Html =>
    markup`<div class="mstrip" role="group" aria-label="This machine">${tile(110, 70, 90)}${tile(80, 50, 160)}${tile(70, 60, 200)}${tile(80, 110, 170)}</div>`
const table = (cls: string, heads: string[], ws: number[], n: number): Html =>
    markup`<div class="twrap"><table class="otable ${cls}"><thead><tr>${heads.map((h) => markup`<th scope="col">${h}</th>`)}</tr></thead><tbody>${Array.from({ length: n }, () => row(ws))}</tbody></table></div>`
const NEEDS = ['Project', 'Who', 'What', 'Since', 'Action']
const PROJECTS = [
    'Status',
    'Project',
    'Phase',
    'Agents',
    'Up',
    'Working',
    'Needs you',
    'Failed',
    'CPU',
    'RAM',
    'Tokens today',
    'Last activity',
    'Account',
]
const capcol = (): Html =>
    markup`<div class="capcol"><h3>${bar(140)}</h3><div class="row"><span>${bar(70)}</span><span>${bar(120)}</span></div><div class="row"><span>${bar(60)}</span><span>${bar(90)}</span></div><div class="row"><span>${bar(80)}</span><span>${bar(60)}</span></div></div>`

/** A region's skeleton. */
export function skeleton(region: string): Html {
    switch (region) {
        case 'home':
            return markup`<div class="hwrap">${strip()}<section><h2 class="htitle">Needs you</h2>${table('nlist', NEEDS, [70, 60, 220, 40, 50], 2)}</section><section><h2 class="htitle">Projects</h2>${table('ptable', PROJECTS, [90, 70, 60, 20, 20, 20, 20, 20, 30, 40, 50, 50, 70], 3)}</section>${skeleton('capacity')}</div>`
        case 'capacity':
            return markup`<section class="capacity" aria-label="Capacity"><h2 class="htitle">Capacity</h2><div class="capgrid">${capcol()}${capcol()}${capcol()}${capcol()}</div></section>`
        case 'list':
            return markup`<div class="tview">${table('', ['State', 'Agent', 'Doing now', 'For', 'Context', 'Msgs ↓↑', 'Background'], [90, 120, 200, 40, 70, 50, 60], 8)}</div>`
        case 'cards':
            return markup`<div class="lwrap">${Array.from({ length: 6 }, () => markup`<div class="arow sk-arow"><span class="ai">${bar(24)}</span><span class="at"><span class="an">${bar(140)}</span><span class="as">${bar(200)}</span></span></div>`)}</div>`
        case 'ihead':
            return markup`<div class="ititle"><span class="ic">${bar(32)}</span><div class="tt"><h2>${bar(120)}</h2><span class="st">${bar(180)}</span></div><span class="btn ico" aria-hidden="true">&nbsp;</span></div>${
                // live, the overview draws no pill while nothing needs you: none is reserved
                V.demo ? markup`<div class="pills"><span class="pill">${bar(90)}</span></div>` : ''
            }`
        case 'ibody':
            return markup`<div class="isec">${Array.from({ length: 3 }, () => markup`<div class="blk"><h3>${bar(110)}</h3><div class="row"><span>${bar(140)}</span><span>${bar(60)}</span></div><div class="row"><span>${bar(110)}</span><span>${bar(80)}</span></div></div>`)}</div>`
        case 'chat':
            return markup`<ul class="convs">${Array.from({ length: 6 }, () => markup`<li><div class="conv sk-conv"><span class="ci">${bar(24)}</span><span class="ct"><span class="c1"><b>${bar(150)}</b></span><span class="c2">${bar(220)}</span></span></div></li>`)}</ul>`
    }
    return markup``
}

/** The graph's skeleton: the operator, the hub and four team boxes with badge places, in the
 *  first view's layout, as SVG for #world; the canvas's view box is the caller's. */
export function graphSkeleton(): Html {
    const box = (i: number): Html => {
        const x = 184 + i * 560
        const dots = [0, 1, 2, 3].map(
            (k) =>
                markup`<circle class="skdot" cx="${x + 240 + (k % 2 ? 112 : -112) * (k ? 1 : 0)}" cy="${518 + Math.floor((k + 1) / 2) * 190}" r="16"/>`,
        )
        return markup`<rect class="zone skzone" x="${x}" y="448" width="480" height="560" rx="18"/>${dots}`
    }
    return markup`<circle class="skdot" cx="1184" cy="40" r="20"/><circle class="skdot" cx="1184" cy="140" r="22"/>${[0, 1, 2, 3].map(box)}`
}

/** A region that has waited 10 s and still waits: what for. */
export const waiting = (what: string): Html =>
    markup`<p class="sknote" role="status">Still reading <code>${what}</code> (claude agents is slow). The rest of the page is current.</p>`
/** A region whose request failed: the contract's message, and a retry. */
export const failed = (what: string, message: string, region: string): Html =>
    markup`<p class="sknote bad" role="alert"><b>${what} could not be read:</b> ${message} <button type="button" class="btn" data-retry="${region}">Retry</button></p>`
