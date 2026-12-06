// The list on a desktop or tablet: each row's data and its columns. The approved design's code
// (site/test/reference/view.html), as a module.

import { fmt, liveEnd, toneVar, visible } from './common'
import { offIn } from './present'
import { W, inWin } from './traffic'
import {
    CARD,
    MSG,
    ORDER,
    OUT,
    OWNS,
    RUNNING,
    ST,
    annAt,
    byId,
    mcpIn,
    resAt,
    segStart,
    shellsAt,
    subsAt,
    tokWin,
    wfAt,
} from './world'
import { doingLine, stateLine } from './names'
import { joinM, markup } from './html'
import { OUTICON } from './bg'
import { icon } from './marks'
import { fmtDur, mwhen } from './time'
import { lastCompact } from './agent-parts'
import { fmtMB } from './res'

export const winFrom = () => liveEnd() - W()
export const bgOf = (id?: any) => {
    const m = liveEnd()
    return { sub: subsAt(id, m).length, sh: shellsAt(id, m).length, wf: wfAt(id, m).length }
}
export const bgText = (b?: any) =>
    [b.sub && `${b.sub} sub`, b.sh && `>_ ${b.sh}`, b.wf && `wf ${b.wf}`]
        .filter(Boolean)
        .join(' · ')
export const mcpText = (id?: any, k?: any) => {
    const l = mcpIn(id, winFrom(), liveEnd())
    if (!l.length) return ''
    const e = l.reduce((s?: any, x?: any) => s + x.err, 0)
    return (
        l
            .slice(0, k || 2)
            .map((x?: any) => `${x.name} ${x.n}`)
            .join(' · ') + (e ? ` · ${e} error${e === 1 ? '' : 's'}` : '')
    )
}
export const lastAct = (a?: any) => {
    const end = liveEnd()
    const ms = MSG.filter((x?: any) => (x.f === a.id || x.to === a.id) && x.m <= end)
    const lm = ms.length ? ms[ms.length - 1].m : -1
    const ss = a.out ? -1 : segStart(a, end)
    return Math.max(lm, ss)
}
export const ROLEBRIEF: any = {
    'service-agent': 'build + track',
    lead: 'leads the team',
    orchestrator: 'delivery + dispatch',
    'e2e-verifier': 'end-to-end journeys',
    designer: 'design + screen ledger',
    'package-engineer': 'shared packages',
    'process-steward': 'process + methodology',
    reviewer: 'one review',
    researcher: 'one question',
}
export function rowData(a?: any) {
    const end = liveEnd(),
        per = perAgentAll(),
        v = per[a.id] || { inn: 0, out: 0, side: 0 },
        run = !a.out && RUNNING.has(a.s),
        p = a.out || a.ctxU ? 0 : a.ctx / a.lim,
        ow = OWNS[a.id]
    return {
        a,
        state: a.out ? 'outside' : a.s,
        // an outside session's own state beside the outside icon, as its panel says it (#318)
        word: ST[a.s].w,
        tone: ST[a.s].tone,
        team: a.out ? 'outside' : a.team,
        role: a.out
            ? a.kind || 'outside session'
            : ow
              ? `${ow[2]} · ${ROLEBRIEF[ow[1]] || ow[1]}`
              : a.role,
        card: a.out ? '' : ow ? `${CARD[ow[1]]} Owns ${ow[2]}.` : '',
        doing: a.out
            ? `talked with ${[...new Set(MSG.filter((x?: any) => x.f === a.id || x.to === a.id).map((x?: any) => (x.f === a.id ? x.to : x.f)))].map((i?: any) => byId[i].n).join(', ')}`
            : run
              ? doingLine(a)
              : stateLine(a),
        since: a.out ? 0 : a.s === 'queued' && a.since != null ? a.since : end - segStart(a, end),
        ctx: run && !a.ctxU ? p : -1,
        tok: tokWin(a),
        inn: v.inn,
        outn: v.out,
        side: v.side,
        mcp: a.out ? '' : mcpText(a.id),
        bg: a.out ? '' : bgText(bgOf(a.id)),
        acct: a.acct || '—',
        last: lastAct(a),
        cpu: resAt(a, end).cpu,
        ram: resAt(a, end).mem,
    }
}
export function perAgentAll() {
    const per: any = {}
    MSG.filter(inWin).forEach((m?: any) => {
        ;[m.f, m.to].forEach((id?: any) => {
            const v = (per[id] = per[id] || { inn: 0, out: 0, side: 0 })
            if (id === m.to) v.inn++
            else v.out++
            if (m.side) v.side++
        })
    })
    return per
}
/** Who the List lists: every agent on the board, and of those its boxes fold into "not running"
 *  the queued and the never started, which the roster still means to run (spec v48). An agent
 *  that exited stays folded, as on the board. */
export const listed = (a?: any): boolean =>
    visible(a) || (!a.throw && offIn(a, a.s) && (a.s === 'queued' || a.s === 'notstarted'))
/** The sessions outside the fleet the List lists: those that talked with it by now. */
export const outsNow = (): any[] =>
    OUT.filter((o?: any) =>
        MSG.some((x?: any) => (x.f === o.id || x.to === o.id) && x.m <= liveEnd()),
    )
/** The List's state groups, as its chips and its By state name them: what needs a person first,
 *  then working, standing down and idle, and the not running last (spec v48). Unknown and the
 *  agents outside the fleet have a chip and a group of their own, only while there are any. */
export const SGROUPS: [string, string, string[]][] = [
    ['need', 'Needs you', ['waiting', 'crashed']],
    ['working', 'Working', ['working', 'starting']],
    ['standing', 'Standing down', ['standing']],
    ['idle', 'Idle', ['idle']],
    ['off', 'Not running', ['queued', 'held', 'asleep', 'exited', 'done', 'notstarted']],
    ['unknown', 'Unknown', ['unknown']],
    ['outside', 'Outside the fleet', ['outside']],
]
export const COLS: any = [
    { k: 'state', h: 'State', w: 200, sort: (r?: any) => ORDER.indexOf(r.state) },
    { k: 'agent', h: 'Agent', w: 210, sort: (r?: any) => r.a.n.toLowerCase() },
    { k: 'role', h: 'Responsible for', w: 220, wide: true },
    { k: 'doing', h: 'Doing now', w: 260 },
    { k: 'since', h: 'For', w: 80, num: true, sort: (r?: any) => r.since },
    { k: 'ctx', h: 'Context', w: 120, num: true, sort: (r?: any) => r.ctx },
    { k: 'tok', h: 'Tokens', w: 90, num: true, wide: true, sort: (r?: any) => r.tok },
    { k: 'msgs', h: 'Msgs ↓↑', w: 100, num: true, sort: (r?: any) => r.inn + r.outn },
    { k: 'cpu', h: 'CPU', w: 70, num: true, wide: true, sort: (r?: any) => r.cpu },
    { k: 'ram', h: 'RAM', w: 90, num: true, wide: true, sort: (r?: any) => r.ram },
    { k: 'mcp', h: 'MCP', w: 170, wide: true, sort: (r?: any) => r.mcp },
    { k: 'bg', h: 'Background', w: 140, sort: (r?: any) => r.bg },
    { k: 'acct', h: 'Account', w: 140, wide: true, sort: (r?: any) => r.acct },
    { k: 'last', h: 'Last activity', w: 120, num: true, wide: true, sort: (r?: any) => r.last },
]
export const cellTxt = (c?: any, r?: any) => {
    switch (c.k) {
        case 'state': {
            const an = r.a.out ? [] : annAt(r.a.id, liveEnd())
            return markup`<span class="tst"><span class="ti">${r.a.out ? OUTICON : icon(r.state)}</span><b data-css="color:${toneVar(r.tone)}">${r.word}</b>${
                an.length
                    ? markup`<em class="tag warnt" data-tip="${r.a.n}|${joinM(
                          an.map((x?: any) => x.text),
                          '|',
                      )}">⚠ ${an.length}</em>`
                    : ''
            }</span>`
        }
        case 'agent':
            return markup`<span class="tag-wrap"><span class="tn">${r.a.n}</span>${r.a.role === 'lead' ? markup`<em class="tag">lead</em>` : ''}${r.a.throw ? markup`<em class="tag">throwaway</em>` : ''}</span>`
        case 'role':
            return markup`<span class="clip" data-tip="${r.a.n}|${r.role}${r.card ? '|' + r.card : ''}">${r.role}</span>`
        case 'doing':
            return markup`<span class="clip" data-tip="${r.a.n}|${r.doing}">${r.doing}</span>`
        case 'since':
            // nothing has run for an agent never started, so it has no For
            return r.a.out || r.state === 'notstarted' ? '—' : fmtDur(Math.max(1, r.since))
        case 'ctx':
            return r.state === 'unknown'
                ? markup`<span class="mutedc" data-tip="${r.a.n}|context unread: the record could not be read">—</span>`
                : r.ctx < 0
                  ? markup`<span class="mutedc">—</span>`
                  : markup`<span class="tctx" data-tip="Context|${r.a.ctx}k of ${r.a.lim}k (${(r.ctx * 100).toFixed(1)}%)|${lastCompact(r.a)}"><span class="bar ${r.ctx >= 0.9 ? 'bad' : r.ctx >= 0.8 ? 'attn' : ''}"><i data-css="width:${Math.min(100, r.ctx * 100).toFixed(0)}%"></i></span>${Math.round(r.ctx * 100)}%</span>`
        case 'tok':
            return r.state === 'unknown'
                ? markup`<span data-tip="${r.a.n}|tokens unread: the record could not be read">—</span>`
                : r.tok
                  ? markup`<span data-tip="Tokens in the window|${fmt(r.tok / 1000)} · from the transcript · ${Math.max(1, Math.round(W() / 5))} samples">${fmt(r.tok / 1000)}</span>`
                  : '—'
        case 'msgs':
            return r.inn + r.outn
                ? markup`${r.inn}↓ ${r.outn}↑${r.side ? markup` <b class="sidec">${r.side}↔</b>` : ''}`
                : '—'
        case 'mcp':
            return r.mcp
                ? markup`<span class="clip" data-tip="MCP in this window|${r.mcp}">${r.mcp}</span>`
                : '—'
        case 'bg':
            return r.bg || '—'
        case 'cpu':
            return r.a.out
                ? '—'
                : r.cpu == null
                  ? markup`<span data-tip="${r.a.n}|unread: the record could not be read">—</span>`
                  : markup`<span data-tip="CPU|${r.cpu}% · 1 sample now · process table">${r.cpu}%</span>`
        case 'ram':
            return r.a.out
                ? '—'
                : r.ram == null
                  ? markup`<span data-tip="${r.a.n}|unread: the record could not be read">—</span>`
                  : !r.ram
                    ? '—'
                    : markup`<span data-tip="${r.a.n}|${fmtMB(r.ram)} resident|${joinM(
                          resAt(r.a, liveEnd()).procs.map(
                              (p?: any) =>
                                  `${p.name.length > 28 ? p.name.slice(0, 28) + '…' : p.name} ${fmtMB(p.mem)}`,
                          ),
                          '|',
                      )}">${fmtMB(r.ram)}</span>`
        case 'acct':
            return r.acct
        case 'last':
            return r.last >= 0 ? mwhen(r.last) : '—'
    }
}
