// The list on a desktop or tablet: the operations table, drawn. The approved design's code
// (site/test/reference/view.html), as a module.

import { T, V, filter } from './state'
import { footLine } from './honest'
import { COLS, cellTxt, listed, outsNow, perAgentAll, rowData } from './table'
import { A, RUNNING, byId } from './world'
import { PERSON, liveEnd, visible } from './common'
import { relatedSet } from './focus'
import { tableLines } from './table-lines'
import { markup } from './html'
import { needs } from './needs'
import { fmtDur } from './time'
import { put } from './dom'
import { bindCommon } from './panel'
import { renderList } from './list'
import { bindListBar, groupSeg, needStrip, pickedGroups, stateChips } from './list-bar'
import { select } from './sheet'

export function renderTable(box?: any) {
    const hadFocus = !!(
            document.activeElement &&
            document.activeElement.matches &&
            document.activeElement.matches('#list tr.trow')
        ),
        keep = box.scrollTop,
        keepX = (box.querySelector('.twrap') || {}).scrollLeft || 0,
        wide = innerWidth >= 1100
    // a filter shows its matches and nothing else, in the order the grouping gives them (spec v48)
    const filtering = !!(filter.size || T.team || T.q),
        tree = T.group !== 'state' && !filtering
    const cols = COLS.filter((c?: any) => wide || !c.wide).concat(
        tree ? [] : [{ k: 'up', h: 'Reports to', w: 150, sort: (r?: any) => r.up || '' }],
    )
    const vis = A.filter(listed),
        outs = outsNow()
    const match = (r?: any) =>
        (!filter.size || filter.has(r.state)) &&
        (!T.team || r.team === T.team) &&
        (!T.q || (r.a.n + ' ' + r.doing + ' ' + r.role).toLowerCase().includes(T.q.toLowerCase()))
    const sorter = (list?: any) => {
        if (!T.sort) return list
        const c = cols.find((x?: any) => x.k === T.sort) || COLS.find((x?: any) => x.k === T.sort)
        if (!c || !c.sort) return list
        return list.slice().sort((p?: any, q?: any) => {
            const x = c.sort(p),
                y = c.sort(q)
            return (x < y ? -1 : x > y ? 1 : 0) * T.dir
        })
    }
    const data: any = new Map(vis.concat(outs).map((a?: any) => [a.id, rowData(a)]))
    data.forEach((r?: any) => {
        r.up = r.a.out ? '—' : r.a.up === 'operator' ? 'operator' : r.a.up
    })
    const lines = tableLines(T.group !== 'state', vis, outs, data, sorter, filtering)
    const team = (r?: any) =>
        r.a.out ? 'outside' : r.a.team === '—' || r.a.team === 'hub' ? 'hub' : r.a.team
    // filters hide non-matching rows but keep the ancestors of the matching ones, so the tree stays readable
    const RS = V.FOCUS ? relatedSet(V.FOCUS) : null
    if (RS && T.relOnly) {
        for (let i = lines.length - 1; i >= 0; i--) {
            const l = lines[i]
            if (l.r && !RS.has(l.r.a.id)) lines.splice(i, 1)
        }
    }
    const hits = lines.filter((l?: any) => l.r && match(l.r))
    const shown = !filtering
        ? lines
        : T.group === 'state'
          ? lines.filter((l?: any) =>
                l.grp ? hits.some((h?: any) => h.gk === l.gk) : hits.includes(l),
            )
          : hits.map((l?: any) => ({ r: l.r, level: 1, parentId: null, kids: 0, desc: 0 }))
    // each state group's header counts the rows under it
    shown.forEach((l?: any) => {
        if (l.gk && l.grp) l.n = shown.filter((x?: any) => x.r && x.gk === l.gk).length
    })
    const rollup = (lead?: any) => {
        const t = A.filter((a?: any) => a.team === lead.a.team && listed(a)),
            run = t.filter((a?: any) => RUNNING.has(a.s)).length,
            bl = t.filter((a?: any) =>
                ['waiting', 'crashed', 'queued', 'held'].includes(a.s),
            ).length,
            per = perAgentAll(),
            msgs = t.reduce(
                (s?: any, a?: any) =>
                    s + ((per[a.id] || {}).inn || 0) + ((per[a.id] || {}).out || 0),
                0,
            ),
            hot = t.filter((a?: any) => RUNNING.has(a.s) && !a.ctxU && a.ctx / a.lim >= 0.8).length
        return `${run}/${t.length} running · ${bl} blocked · ${msgs} msgs · ${hot} near compaction`
    }
    const ind = (l?: any) => 8 + l.level * 18
    const guide = (l?: any, i?: any) => {
        if (l.level < 2) return ''
        const nxt = shown.slice(i + 1).find((x?: any) => x.level <= l.level)
        const last = !nxt || nxt.level < l.level
        return markup`<span class="tguide" aria-hidden="true">${last ? '└' : '├'}</span>`
    }
    const n = needs(),
        w = A.filter((a?: any) => visible(a) && a.s === 'waiting').length
    // the panel's Overview says what needs you while it is open, all but every account past its
    // line, which no chip can count: that stays over the table
    const sn = V.panelOpen ? n.filter((x?: any) => x.acct) : n
    const teams: any = [
        ...new Set(
            vis
                .map((a?: any) => (a.team === '—' ? 'hub' : a.team))
                .concat(outs.length ? ['outside'] : []),
        ),
    ]
    const rows = [...data.values()],
        run = vis.filter((a?: any) => RUNNING.has(a.s)).length,
        // one count of the fleet, as the phone's: the outside only while their rows are shown
        of = vis.length + (hits.some((h?: any) => h.r.a.out) ? outs.length : 0),
        picked = pickedGroups()
    const filt = markup`<div class="tfil">${stateChips(rows)}
      <select data-tteam aria-label="Team"><option value="">Team: all</option>${teams.map((t?: any) => markup`<option ${T.team === t ? 'selected' : ''} value="${t === 'hub' ? '—' : t}">Team: ${t}</option>`)}</select>
      ${groupSeg()}
      <input type="search" data-tq value="${T.q}" placeholder="Search agent, ticket, repo" aria-label="Search">
      ${V.FOCUS ? markup`<label class="chk"><input type="checkbox" data-trel ${T.relOnly ? 'checked' : ''}> Related to ${byId[V.FOCUS].n} only</label>` : ''}
      <span class="tsum">${filtering ? markup`${picked.length ? `${picked.join(' + ')} · ` : ''}${hits.length} of ${of} · <button type="button" class="lnk" data-tclear>Clear</button>` : `${run} of ${vis.length} running`}</span></div>`
    const head = markup`<thead><tr>${cols.map((c?: any, i?: any) => markup`<th scope="col" class="${c.num ? 'num' : ''} ${i < 2 ? 'stk stk' + i : ''} h-${c.k}" data-css="min-width:${c.w}px" ${c.sort ? markup`aria-sort="${T.sort === c.k ? (T.dir > 0 ? 'ascending' : 'descending') : 'none'}"` : ''}>${c.sort ? markup`<button type="button" data-tsort="${c.k}">${c.h}${T.sort === c.k ? (T.dir > 0 ? ' ▲' : ' ▼') : ''}</button>` : c.h}</th>`)}</tr></thead>`
    const tri = (l?: any, id?: any) =>
        l.kids
            ? markup`<button type="button" class="tri" data-tcol="${id}" aria-expanded="${!T.collapsed.has(id)}" aria-label="${T.collapsed.has(id) ? 'Expand' : 'Collapse'} ${byId[id] ? byId[id].n : id}">${T.collapsed.has(id) ? '▸' : '▾'}</button>`
            : markup`<span class="tri0"></span>`
    const tcol = (t?: any) => `var(--team-${t})`
    const rowHTML = (l?: any, i?: any) => {
        if (l.op) {
            return markup`<tr class="trow oprow" data-level="0" data-id="op" data-desc="${lines.length}"><td class="stk stk0"><span class="tst"><span class="ti">${PERSON()}</span><b>you</b></span></td><td class="stk stk1 c-agent" data-css="padding-left:${ind(l)}px"><span class="tag-wrap"><span class="tn">operator</span><em class="tag">pinned</em></span></td><td colspan="${cols.length - 2}">${w ? markup`<b data-css="color:var(--attn)">${w} waiting on you</b> · ` : ''}the one human: the hub and the Steward report to you</td></tr>`
        }
        if (l.grp) {
            return markup`<tr class="grow ${tree ? 'trow' : ''} ${l.gk === 'need' ? 'gneed' : ''}" data-level="0" data-id="grp:${l.gk || l.grp}"><th colspan="${cols.length}" scope="rowgroup"><span class="gbtn"><b>${l.grp === 'outside' ? 'Outside the fleet' : l.grp}${l.n ? ` · ${l.n}` : ''}</b></span></th></tr>`
        }
        if (l.subhead) {
            return markup`<tr class="trow subhead" data-level="${l.level}" data-parent="${l.parentId}" data-id="subs:${l.parentId}"><td class="stk stk0"></td><td class="stk stk1 c-agent" data-css="padding-left:${ind(l)}px">${guide(l, i)}<button type="button" class="tri" data-tsub="${l.parentId}" aria-expanded="${l.open}">${l.open ? '▾' : '▸'}</button> <span class="muted2">${l.n} subagent${l.n === 1 ? '' : 's'}${l.run ? `, ${l.run} running` : ''}</span></td><td colspan="${cols.length - 2}"></td></tr>`
        }
        if (l.sub) {
            const s = l.sub,
                end = liveEnd(),
                st =
                    s.failed && s.end <= end ? 'failed' : s.end && s.end <= end ? 'done' : 'running'
            return markup`<tr class="trow subrow" data-level="${l.level}" data-parent="subs:${l.parentId}"><td class="stk stk0"><span class="tst"><b data-css="color:${st === 'failed' ? 'var(--bad)' : st === 'running' ? 'var(--good)' : 'var(--muted)'}">${st}</b></span></td><td class="stk stk1 c-agent" data-css="padding-left:${ind(l)}px">${guide(l, i)}<span class="tn">${s.type}</span><em class="tag">subagent</em></td>${cols.slice(2).map((c?: any) => markup`<td class="${c.num ? 'num' : ''} c-${c.k}">${c.k === 'doing' ? markup`<span class="clip" data-tip="${s.type}|${s.desc}">${s.desc}</span>` : c.k === 'since' ? fmtDur(Math.max(1, (s.end && s.end <= end ? s.end : end) - s.start)) : c.k === 'tok' ? s.tok : c.k === 'up' ? '→ ' + byId[l.parentId].n : ''}</td>`)}</tr>`
        }
        const r = l.r,
            lead = r.a.role === 'lead',
            id = r.a.id
        return markup`<tr class="trow ${lead ? 'lead' : ''} ${V.selected === id ? 'sel' : ''} ${RS && !RS.has(id) ? 'mutrow' : ''} ${l.gk === 'off' ? 'offrow' : ''}" tabindex="0" data-sel="${id}" data-id="${id}" data-level="${l.level}" data-parent="${l.parentId || ''}" data-desc="${l.desc || 0}" data-css="--rail:${tcol(team(r))}">${cols.map(
            (c?: any, ci?: any) => {
                let v =
                    c.k === 'up'
                        ? r.up === '—'
                            ? '—'
                            : '→ ' + r.up
                        : lead && c.k === 'role' && tree
                          ? markup`<span class="clip" data-tip="${r.a.n}: the team|${rollup(r)}">${rollup(r)}</span>`
                          : cellTxt(c, r)
                if (c.k === 'agent') v = markup`${guide(l, i)}${tree ? tri(l, id) : ''}${v}`
                return markup`<td class="${c.num ? 'num' : ''} ${ci < 2 ? 'stk stk' + ci : ''} c-${c.k}" ${c.k === 'agent' ? markup`data-css="padding-left:${ind(l)}px"` : ''}>${v}</td>`
            },
        )}</tr>`
    }
    put(
        box,
        markup`${markup`<div class="tview">${sn.length ? needStrip(sn) : ''}${filt}<div class="twrap"><table class="otable ${tree ? 'is-tree' : ''}">${head}<tbody>${shown.map(rowHTML)}</tbody></table></div><p class="lfoot">${footLine("Mock-up · example data · read from Claude's own files, no database (v1).")} History reaches back as far as Claude keeps transcripts (30 days by default); skein's own event spool can keep longer in v2.</p></div>`}`,
    )
    box.scrollTop = keep
    box.querySelector('.twrap').scrollLeft = keepX
    bindCommon(box)
    box.querySelectorAll('[data-tsort]').forEach(
        (b?: any) =>
            (b.onclick = () => {
                const k = b.dataset.tsort
                if (T.sort === k) T.dir = -T.dir
                else {
                    T.sort = k
                    T.dir = 1
                }
                renderList()
            }),
    )
    box.querySelectorAll('[data-tcol]').forEach(
        (b?: any) =>
            (b.onclick = (e?: any) => {
                e.stopPropagation()
                const id = b.dataset.tcol
                T.collapsed.has(id) ? T.collapsed.delete(id) : T.collapsed.add(id)
                renderList()
            }),
    )
    box.querySelectorAll('[data-tsub]').forEach(
        (b?: any) =>
            (b.onclick = (e?: any) => {
                e.stopPropagation()
                const id = b.dataset.tsub
                T.subsOpen.has(id) ? T.subsOpen.delete(id) : T.subsOpen.add(id)
                renderList()
            }),
    )
    box.querySelectorAll('[data-tteam]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                T.team = x.value
                renderList()
            }),
    )
    bindListBar(box)
    box.querySelectorAll('[data-trel]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                T.relOnly = x.checked
                renderList()
            }),
    )
    box.querySelectorAll('[data-tq]').forEach((x?: any) => {
        x.oninput = () => {
            T.q = x.value
            const pos = x.selectionStart
            renderList()
            const nx = box.querySelector('[data-tq]')
            nx.focus()
            nx.setSelectionRange(pos, pos)
        }
    })
    box.querySelectorAll('tr.trow[data-sel]').forEach((tr?: any) => {
        tr.onmouseenter = () => {
            V.lastHover = tr.dataset.sel
        }
        tr.onkeydown = (e?: any) => {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault()
                const all: any = [...box.querySelectorAll('tr.trow[data-sel]')],
                    i = all.indexOf(tr),
                    nx = all[i + (e.key === 'ArrowDown' ? 1 : -1)]
                if (nx) {
                    nx.focus()
                    T.focus = nx.dataset.sel
                }
            } else if (e.key === 'Enter') {
                e.preventDefault()
                select(tr.dataset.sel, false)
            } else if ((e.key === 'ArrowLeft' || e.key === 'ArrowRight') && tree) {
                const id = tr.dataset.sel
                if (e.key === 'ArrowLeft') T.collapsed.add(id)
                else T.collapsed.delete(id)
                renderList()
            }
        }
        tr.onfocus = () => {
            T.focus = tr.dataset.sel
        }
    })
    if (hadFocus && T.focus) {
        const f = box.querySelector(`tr.trow[data-sel="${T.focus}"]`)
        if (f) f.focus({ preventScroll: true })
    }
}
