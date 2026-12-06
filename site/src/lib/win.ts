// The window presets, the day jump, and the buckets the heatmap counts in. The approved design's
// code (site/test/reference/view.html), as a module.

import { V, WINDEF, chat } from './state'
import { drawTrack, fixDetail, updateMode } from './track'
import { W, traffic, winLabel } from './traffic'
import { renderPanel } from './panel'
import { renderList } from './list'
import { markup } from './html'
import { DAY, DOW, NOWM, TODAY0, dateOf, dayStart, mclock, mday, p2 } from './time'
import { liveEnd } from './common'
import { showAt, stopPlay } from './replay'
import { closePop } from './pops'
import { moment } from './load'

export function setWin(k?: any) {
    V.WINK = k
    chat.order = null
    fixDetail(true)
    updateMode()
    traffic()
    renderPanel()
    renderList()
    void moment()
}
export const winSeg = () =>
    markup`<div class="seg wrapseg" role="group" aria-label="Time window">${Object.entries(WINDEF).map(([k, [, l]]: any) => markup`<button type="button" data-win="${k}" aria-pressed="${V.WINK === k}">${l}</button>`)}</div>`
export const winText = () =>
    V.past
        ? `Window: the last ${winLabel()} as at ${mday(V.scrubM)} ${mclock(V.scrubM)}`
        : `Window: the last ${winLabel()}, live`
/** The 31 days the band shows, oldest first. */
export const DAYS = (): number[] =>
    Array.from({ length: 31 }, (_?: any, i?: any) => TODAY0 - (30 - i) * DAY)
export const daySel = (id?: any) =>
    markup`<label class="dayjump">Jump to day <select ${id ? markup`id="${id}"` : markup`data-daysel`}>${DAYS()
        .slice()
        .reverse()
        .map(
            (d?: any) =>
                markup`<option value="${d}" ${dayStart(liveEnd()) === d ? 'selected' : ''}>${mday(d)}${d === TODAY0 ? ' (today)' : ''}</option>`,
        )}</select></label>`
export function jumpDay(d?: any) {
    stopPlay()
    V.WINK = d === TODAY0 ? V.WINK : '24h'
    const m = d === TODAY0 ? NOWM : d + DAY - 1
    showAt(m)
    V.DS = Math.max(0, d)
    V.DE = Math.min(NOWM, d + DAY)
    drawTrack()
    closePop()
}
export function bucket() {
    const w = W()
    return w <= 60 ? 5 : w <= 240 ? 15 : w <= 2 * DAY ? 60 : DAY
}
export function bucketLabel(m?: any, B?: any) {
    return B >= DAY
        ? `${DOW[dateOf(m).getDay()]} ${dateOf(m).getDate()}`
        : B >= 60
          ? `${p2(dateOf(m).getHours())}h`
          : mclock(m)
}
