// Background work, MCP and outside contacts. The approved design's code
// (site/test/reference/view.html), as a module.

import { joinM, markup, type Value } from './html'
import { atT, liveEnd, visible } from './common'
import {
    A,
    MCPIDS,
    MSG,
    SNAPMCP,
    SUBS,
    byId,
    isOut,
    mcpIn,
    resAt,
    shellsAt,
    subsAt,
    wfAt,
} from './world'
import { W, inWin, winLabel } from './traffic'
import { fmtDur, mwhen } from './time'
import { fmtMB } from './res'
import { V } from './state'
import { ready } from './regions'

export const OUTICON = markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="15" fill="var(--surface)" stroke="var(--slate)" stroke-width="2.5" stroke-dasharray="4 3"/><path d="M-5 5 L6 -6 M-1 -6 H6 V1" stroke="var(--slate)" stroke-width="2.6" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>`
export function bgHTML(a?: any) {
    const m = liveEnd(),
        subsAll = (SUBS[a.id] || []).filter((s?: any) => s.start <= m),
        run = subsAt(a.id, m),
        sh = shellsAt(a.id, m),
        wf = wfAt(a.id, m),
        mc = mcpIn(a.id, m - W(), m)
    const dur = (s?: any) => fmtDur(Math.max(1, (s.end && s.end <= m ? s.end : m) - s.start))
    let h: Value = ''
    if (sh.length || wf.length || run.length)
        h = markup`${h}<div class="blk"><h3>Running ${atT()}</h3><ul class="rlist">${sh.map(
            (x?: any) => {
                const pr = resAt(a, m).procs.find((p?: any) => p.name === x.cmd) || {
                    mem: 0,
                    cpu: 0,
                }
                return markup`<li><span class="rk">${x.kind === 'monitor' ? 'monitor' : '>_ shell'}</span><code>${x.cmd}</code><span class="rs">running · ${fmtDur(Math.max(1, m - x.start))} · ${fmtMB(pr.mem)} · ${pr.cpu}% CPU</span></li>`
            },
        )}${wf.map((x?: any) => markup`<li><span class="rk">workflow</span><span>${x.name}</span><span class="rs">running · ${x.step} · ${fmtDur(Math.max(1, m - x.start))} · in the claude process</span></li>`)}${run.map((x?: any) => markup`<li><span class="rk">subagent</span><span>${x.type}: ${x.desc}</span><span class="rs">running · ${dur(x)}</span></li>`)}</ul></div>`
    if (subsAll.length)
        h = markup`${h}<div class="blk"><h3>Subagents</h3><ul class="rlist">${subsAll.map(
            (x?: any) => {
                const st =
                    x.failed && x.end <= m ? 'failed' : x.end && x.end <= m ? 'done' : 'running'
                return markup`<li><span class="rk ${st}">${st}</span><span><b>${x.type}</b> · ${x.desc}</span><span class="rs">${dur(x)} · ${x.tok} tokens${st === 'running' ? ' · ≈ 45 MB in the claude process' : ''}</span></li>`
            },
        )}</ul></div>`
    if (mc.length)
        h = markup`${h}<div class="blk"><h3>MCP, in the last ${winLabel()}</h3><ul class="rlist">${mc.map(
            (x?: any) =>
                markup`<li><span class="rk">${x.name}</span><span>${joinM(
                    Object.entries(x.tools)
                        .sort((p?: any, q?: any) => q[1] - p[1])
                        .map(([t, c]: any) => `${t} ${c}`),
                    ' · ',
                )}</span><span class="rs">${x.n} call${x.n === 1 ? '' : 's'}${x.err ? markup` · <b class="sidec">${x.err} error${x.err === 1 ? '' : 's'}</b>` : ''} · last ${mwhen(x.last)}</span></li>`,
        )}</ul></div>`
    return h
}
export function fleetBgHTML() {
    const m = liveEnd()
    let sh = 0,
        mon = 0,
        wf = 0,
        sub = 0
    A.forEach((a?: any) => {
        if (!visible(a)) return
        // monitors are called monitors, not shells
        shellsAt(a.id, m).forEach((x?: any) => (x.kind === 'monitor' ? mon++ : sh++))
        wf += wfAt(a.id, m).length
        sub += subsAt(a.id, m).length
    })
    const tot: any = {}
    // the window's calls when its activity is served, else the snapshot's, over its last 24
    // hours, never "no MCP calls" while the snapshot lists them
    const win = V.demo || ready('window')
    if (win)
        MCPIDS().forEach((id?: any) =>
            mcpIn(id, m - W(), m).forEach((x?: any) => {
                tot[x.name] = (tot[x.name] || 0) + x.n
            }),
        )
    else if (!V.past) SNAPMCP.forEach((x?: any) => (tot[x.name] = x.n))
    const top = Object.entries(tot).sort((p?: any, q?: any) => q[1] - p[1])
    const span = win ? `in the last ${winLabel()}` : 'the last 24 hours'
    // live, the count is drawn only once some agent's background was read: 0 is never unread
    const read = V.demo || A.some((a?: any) => visible(a) && !a.bgU)
    return markup`<div class="blk"><h3>Background work, ${atT()}</h3>${read ? markup`<p class="note">${sh} shell${sh === 1 ? '' : 's'} · ${mon ? `${mon} monitor${mon === 1 ? '' : 's'} · ` : ''}${wf} workflow${wf === 1 ? '' : 's'} · ${sub} subagent${sub === 1 ? '' : 's'} running across the fleet</p>` : ''}${
        win || top.length
            ? markup`<h3>MCP servers, ${span}</h3><p class="note">${
                  top.length
                      ? joinM(
                            top.map(([n, c]: any) => `${n} ${c}`),
                            ' · ',
                        )
                      : 'no MCP calls in this window'
              }</p>`
            : ''
    }</div>`
}
export function outsideHTML() {
    const inw = MSG.filter((x?: any) => x.out && inWin(x))
    if (!inw.length) return ''
    const pairs: any = {}
    inw.forEach((x?: any) => {
        const o = isOut(x.f) ? x.f : x.to,
            f = isOut(x.f) ? x.to : x.f,
            k = [o, f].sort().join('~')
        ;(pairs[k] = pairs[k] || { o, f, n: 0, last: 0 }).n++
        pairs[k].last = Math.max(pairs[k].last, x.m)
    })
    return markup`<div class="blk"><h3>Talked outside the fleet: ${Object.keys(pairs).length}</h3><ul class="items">${Object.entries(pairs).map(([k, p]: any) => markup`<li><button type="button" class="item" data-conv="p:${k}">${OUTICON}<span class="it"><b>${byId[p.o].n} ↔ ${byId[p.f].n}</b><span>${p.n} message${p.n === 1 ? '' : 's'} · last ${mwhen(p.last)} · ${byId[p.o].kind || 'not in the roster'}</span></span><span class="chev">›</span></button></li>`)}</ul></div>`
}
