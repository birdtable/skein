// Chat: conversations rebuilt from both sides' transcripts, and a thread. The approved design's
// code (site/test/reference/view.html), as a module.

import { joinM, markup, type Value } from './html'
import { liveEnd, toneVar } from './common'
import { A, LANES, MSG, ST, byId, isOut, pvOf, stateAt } from './world'
import { inWin } from './traffic'
import { V, chat } from './state'
import { OUTICON } from './bg'
import { icon } from './marks'
import { mwhen } from './time'
import { backBtn, closeBtn } from './agent-parts'
import { histHTML } from './heat'
import { chatFrozen, renderPanel } from './panel'
import { winText } from './win'
import { layoutPanel, markSel } from './sheet'
import { narrow, store } from './els'
import { renderList } from './list'

export const PV: any = {
    both: 'both sides matched',
    sent: "sent · sender's transcript only",
    received: "received · receiver's transcript only",
}
export const ROOMICON = markup`<svg viewBox="-24 -24 48 48" aria-hidden="true"><circle r="17" fill="var(--sunk)" stroke="var(--slate)" stroke-width="3"/><text y="6" text-anchor="middle" font-size="17" font-weight="700" font-family="var(--mono)" fill="var(--slate)">#</text></svg>`
export const CHATICON = markup`<svg viewBox="0 0 16 16" fill="none" stroke="var(--action)" stroke-width="1.5" aria-hidden="true"><path d="M2 3h8.5v6H5.5L3 11V9H2z" stroke-linejoin="round"/><path d="M12 6h2v6h-1v2l-2.2-2H7.5v-1" stroke-linejoin="round"/></svg>`
export function convos() {
    const end = liveEnd(),
        ms = MSG.map((m?: any, i?: any) => ({ m, i }))
            .filter((o?: any) => o.m.m <= end)
            .sort((p?: any, q?: any) => p.m.m - q.m.m || p.i - q.i),
        out: any = new Map()
    const add = (key?: any, o?: any, mk?: any) => {
        if (!out.has(key)) out.set(key, mk())
        out.get(key).ms.push(o)
    }
    ms.forEach((o?: any) => {
        const a = byId[o.m.f],
            b = byId[o.m.to],
            ids = [a.id, b.id].sort(),
            pk = 'p:' + ids.join('~')
        add(pk, o, () => ({
            key: pk,
            kind: 'pair',
            ids,
            title: `${byId[ids[0]].n} ↔ ${byId[ids[1]].n}`,
            ms: [],
        }))
        if (a.team === b.team && LANES.some((l?: any) => l[0] === a.team && l[1]))
            add('t:' + a.team, o, () => ({
                key: 't:' + a.team,
                kind: 'room',
                team: a.team,
                ids: A.filter((x?: any) => x.team === a.team).map((x?: any) => x.id),
                title: `${a.team} team room`,
                ms: [],
            }))
    })
    return [...out.values()]
        .map((c?: any) => {
            c.win = c.ms.filter((o?: any) => inWin(o.m)).length
            c.last = c.ms[c.ms.length - 1]
            c.side = c.ms.some((o?: any) => o.m.side && inWin(o.m))
            return c
        })
        .sort(
            (p?: any, q?: any) =>
                +(q.kind === 'room') - +(p.kind === 'room') || q.last.m.m - p.last.m.m,
        )
}
export const convOK = (c?: any) =>
    (!chat.agent || c.ids.includes(chat.agent)) &&
    (!chat.team || c.team === chat.team || c.ids.some((id?: any) => byId[id].team === chat.team))
export const convRow = (c?: any) => {
    const l = c.last.m,
        s = byId[l.f]
    return markup`<li><button type="button" class="conv ${c.win ? '' : 'old'}" data-conv="${c.key}" data-m="${l.m}"><span class="ci">${c.kind === 'room' ? ROOMICON : c.ids.some(isOut) ? OUTICON : icon(s.s)}</span><span class="ct"><span class="c1"><b>${c.title}${c.ids.some(isOut) ? markup` <em class="tag">outside</em>` : ''}</b><span class="tm">${mwhen(l.m)}</span></span><span class="c2" data-content>${s.n}: ${l.s}</span></span>${c.win ? markup`<span class="cnt ${c.side ? 'side' : ''}" title="${c.win} in the window${c.side ? ', with a sideways message' : ''}">${c.win}</span>` : ''}</button></li>`
}
export const RO = markup`<p class="note">Read-only: rebuilt from the transcripts (SendMessage on the sender's side, the cross-session message on the receiver's). To reply, use Open in Claude on the agent.</p>`
export function chatHTML() {
    const cs = convos(),
        c = chat.sub === 'thread' ? cs.find((x?: any) => x.key === chat.key) : null
    if (chat.sub === 'thread' && !c) {
        chat.sub = 'list'
        chat.key = null
    }
    const seg = markup`<div class="seg" role="group" aria-label="Chat view"><button type="button" data-chatsub="list" aria-pressed="${chat.sub !== 'heat'}">Conversations</button><button type="button" data-chatsub="heat" aria-pressed="${chat.sub === 'heat'}">Over time</button></div>`
    const back = c
        ? markup`<button type="button" class="back" data-chatback aria-label="Back to the conversations">‹ Chats</button>`
        : backBtn
    const head = markup`<div class="ititle"><span class="ic">${c ? (c.kind === 'room' ? ROOMICON : CHATICON) : CHATICON}</span><div class="tt"><h2 title="${c ? c.title : 'Chat'}">${c ? c.title : 'Chat'}</h2><span class="st" data-css="color:var(--muted)">${c ? `${c.kind === 'room' ? 'team room' : 'conversation'} · ${c.ms.length} message${c.ms.length === 1 ? '' : 's'}` : 'agent to agent · read-only'} · ${V.past ? 'up to ' + mwhen(V.scrubM) : 'live'}</span></div>${back}${closeBtn}</div>${c ? '' : seg}`
    let body: Value = ''
    if (chat.sub === 'heat') body = histHTML()
    else if (c) {
        const list = chat.all ? c.ms : c.ms.filter((o?: any) => inWin(o.m)),
            earlier = c.ms.length - list.length
        body = markup`${earlier ? markup`<button type="button" class="btn" data-earlier>Show ${earlier} earlier message${earlier === 1 ? '' : 's'}</button>` : ''}<ol class="thread">${joinM(
            list.map(({ m, i }: any) => {
                const a = byId[m.f],
                    st = a.out ? 'idle' : stateAt(a, m.m) || a.s,
                    txt = m.x || m.s,
                    long = txt.length > 150,
                    open = chat.open.has(i),
                    pv = pvOf(m)
                return markup`<li class="bub ${m.side ? 'side' : ''} ${long && open ? 'open' : ''} ${chat.focus === i ? 'focus' : ''}" id="msg-${i}" data-m="${m.m}"><span class="bb">${a.out ? OUTICON : icon(st)}</span><div class="bc"><div class="bh"><b data-css="color:${toneVar(ST[st].tone)}">${a.n}</b><span class="to" title="${m.inf ? `inferred: a session named ${byId[m.to].n} [ref], read as this project's` : ''}">→ ${byId[m.to].n}</span><span class="tm">${mwhen(m.m)}</span></div><p class="btx ${long ? 'clamp' : ''}" data-content>${txt}</p>${long ? markup`<button type="button" class="more" data-more="${i}">${open ? 'less' : 'more'}</button>` : ''}<div class="bm"><span class="prov ${pv}">${PV[pv]}</span>${m.side ? markup`<span class="sideflag">↔ sideways, skipped the lead</span>` : ''}${m.out ? markup`<span class="sideflag outf">outside the fleet</span>` : ''}</div></div></li>`
            }),
            '',
        )}</ol>${RO}`
    } else {
        const ag = [...new Set(MSG.flatMap((m?: any) => [m.f, m.to]))]
            .map((id?: any) => byId[id])
            .sort((p?: any, q?: any) => p.n.localeCompare(q.n))
        let shown = cs.filter(convOK),
            fresh = 0
        if (chatFrozen() && chat.order) {
            const idx: any = new Map(chat.order.map((k?: any, n?: any) => [k, n]))
            fresh = shown.filter((c?: any) => !idx.has(c.key) || c.last.m.m > chat.orderAt).length
            shown = shown
                .filter((c?: any) => idx.has(c.key))
                .sort((p?: any, q?: any) => idx.get(p.key) - idx.get(q.key))
        } else {
            chat.order = shown.map((c?: any) => c.key)
            chat.orderAt = liveEnd()
        }
        body = markup`<div class="cfil"><label>Agent<select data-chatagent><option value="">all agents</option>${ag.map((a?: any) => markup`<option value="${a.id}" ${chat.agent === a.id ? 'selected' : ''}>${a.n}</option>`)}</select></label><label>Team<select data-chatteam><option value="">all teams</option>${LANES.map((l?: any) => markup`<option value="${l[0]}" ${chat.team === l[0] ? 'selected' : ''}>${l[0]}</option>`)}</select></label></div>
        <p class="note">${winText()}</p><div class="newslot">${fresh ? markup`<button type="button" class="btn newpill" data-resort>${fresh} new ↑</button>` : ''}</div><ul class="convs">${joinM(shown.map(convRow), '') || markup`<li class="note">No conversations match.</li>`}</ul>${RO}`
    }
    return [head, markup`<div class="isec">${body}</div>`]
}
export function openChat(o?: any) {
    o = o || {}
    V.mode = 'chat'
    V.selected = null
    markSel()
    if (o.agent !== undefined) {
        chat.agent = o.agent
        chat.team = ''
    }
    if (o.key) {
        chat.sub = 'thread'
        chat.key = o.key
        chat.all = false
    } else {
        chat.sub = o.sub || 'list'
        chat.key = null
    }
    chat.focus = o.focus != null ? o.focus : null
    chat.order = null
    if (chat.focus != null && !inWin(MSG[chat.focus])) chat.all = true
    if (narrow()) V.snap = 'full'
    if (!V.panelOpen) {
        V.panelOpen = true
        store.set('skein-view.panel', 'open')
    }
    V.lastKey = ''
    renderPanel()
    layoutPanel()
    renderList()
}
