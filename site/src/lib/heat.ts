// Chat's "Over time": who talked, per bucket, and the newest messages. The approved design's code
// (site/test/reference/view.html), as a module.

import { liveEnd } from './common'
import { W, inWin } from './traffic'
import { bucket, bucketLabel, winText } from './win'
import { DAY, NOWM, dayStart, mwhen } from './time'
import { A, MSG, OUT, byId } from './world'
import { joinM, markup } from './html'

export function histHTML() {
    const end = liveEnd(),
        w = W(),
        B = bucket(),
        from = B >= DAY ? dayStart(end - w + 1) : B >= 60 ? end - w : end - w,
        nb = Math.ceil((end - from) / B),
        inw = MSG.filter(inWin)
    const ids: any = [...new Set(inw.flatMap((m?: any) => [m.f, m.to]))],
        rows = A.filter((a?: any) => ids.includes(a.id)).concat(
            OUT.filter((o?: any) => ids.includes(o.id)),
        )
    const cell = (id?: any, k?: any) => {
        const b0 = from + k * B,
            b1 = b0 + B,
            ms = inw.filter((m?: any) => (m.f === id || m.to === id) && m.m >= b0 && m.m < b1)
        return { b0, b1, ms }
    }
    const grid = rows.map((a?: any) =>
        Array.from({ length: nb }, (_?: any, k?: any) => cell(a.id, k)),
    )
    const max = Math.max(1, ...grid.flat().map((c?: any) => c.ms.length))
    const every = Math.max(1, Math.ceil(nb / (innerWidth < 700 ? 4 : 8)))
    const tip = (a?: any, c?: any) => {
        const sent = c.ms.filter((m?: any) => m.f === a.id).length,
            rec = c.ms.length - sent,
            side = c.ms.filter((m?: any) => m.side).length,
            out = c.ms.filter((m?: any) => m.out).length,
            cp: any = {}
        c.ms.forEach((m?: any) => {
            const o = m.f === a.id ? m.to : m.f
            cp[o] = (cp[o] || 0) + 1
        })
        const top = Object.entries(cp).sort((p?: any, q?: any) => q[1] - p[1])[0]
        return `${a.n}|${mwhen(c.b0)} – ${mwhen(Math.min(c.b1, end))}|${sent} sent · ${rec} received|${side} sideways · ${out} outside the fleet|${top ? 'most with ' + byId[top[0]].n + ' (' + top[1] + ')' : 'no messages'}`
    }
    const table = rows.length
        ? markup`<div class="hscroll"><table class="heat"><thead><tr><th class="nm"></th>${Array.from({ length: nb }, (_?: any, k?: any) => markup`<th>${k % every === 0 ? bucketLabel(from + k * B, B) : ''}</th>`)}</tr></thead><tbody>${rows.map((a?: any, ri?: any) => markup`<tr><td class="nm" title="${a.n}">${a.n}${a.out ? markup` <em class="tag">outside</em>` : ''}</td>${grid[ri]!.map((c?: any) => markup`<td><button type="button" data-hm="${Math.min(NOWM, c.b1)}" data-ag="${a.id}" data-b0="${c.b0}" data-b1="${c.b1}" data-tip="${tip(a, c)}" aria-label="${tip(a, c).replace(/\|/g, ', ')}" data-css="opacity:${c.ms.length ? (0.25 + (0.75 * c.ms.length) / max).toFixed(2) : 0.07}"></button></td>`)}</tr>`)}</tbody></table></div>`
        : markup`<p class="note">No messages in this window.</p>`
    const newest = inw.slice().sort((x?: any, y?: any) => y.m - x.m),
        shown = newest.slice(0, 40)
    const list = joinM(
        shown.map(
            (m?: any) =>
                markup`<li data-m="${m.m}" class="${m.side ? 'side' : ''}${m.out ? ' out' : ''}"><span class="tm">${mwhen(m.m)}</span><div><span class="dir">${byId[m.f].n} → ${byId[m.to].n}${m.side ? ' · sideways' : ''}${m.out ? ' · outside the fleet' : ''}</span><span class="tx" data-content>${m.s}</span></div></li>`,
        ),
        '',
    )
    const unit = B >= DAY ? 'day' : B >= 60 ? 'hour' : B + ' minutes'
    return markup`<div class="blk"><h3>Window</h3><p class="hsum">${winText()} · ${inw.length} messages · ${inw.filter((m?: any) => m.side).length} sideways · ${inw.filter((m?: any) => m.out).length} outside · ${mwhen(Math.max(0, end - w))} – ${mwhen(end)}</p></div>
      <div class="blk"><h3>Who talked, per ${unit}</h3>${table}<div class="hkey" aria-label="Colour scale"><span>fewer</span>${[0.07, 0.3, 0.55, 0.8, 1].map((o?: any) => markup`<i data-css="opacity:${o}"></i>`)}<span>more messages</span></div><p class="note">Tap a cell to open that conversation there.</p></div>
      <div class="blk"><h3>Messages, newest first</h3>${list ? markup`<ul class="mlist">${list}</ul>` : markup`<p class="note">None.</p>`}${newest.length > shown.length ? markup`<p class="note">${newest.length - shown.length} more in this window: open Chat to read them by conversation.</p>` : ''}<p class="note">Read from the transcripts: SendMessage calls and the messages each session received. History reaches back as far as Claude keeps transcripts, 30 days by default.</p></div>`
}
