// The table's rows in order, as the reference's renderTable builds them (site/test/reference/
// view.html): a tree from the operator down, or grouped by state.

import { T } from './state'
import { HUBID, LANES, STEWID, SUBS, byId, byName } from './world'
import { SGROUPS, listed } from './table'
import { liveEnd } from './common'

export function tableLines(
    tree: boolean,
    vis: any[],
    outs: any[],
    data: any,
    sorter: (l: any) => any,
    // a filtered list is every match, so no lead is folded away
    open = false,
): any[] {
    // the tree: operator → hub and direct reports → leads → their agents → throwaways under whoever started them → subagents
    const kids = (id?: any) => {
        const nm = id === 'op' ? 'operator' : byId[id].n
        let ks = vis.filter((a?: any) => a.up === nm).map((a?: any) => data.get(a.id))
        if (id === HUBID) {
            ks.sort((p?: any, q?: any) => {
                const k = (r?: any) => (r.a.role === 'lead' ? 0 : r.a.throw ? 2 : 1)
                return (
                    k(p) - k(q) ||
                    ((r?: any) => {
                        const i = LANES.findIndex((l?: any) => l[1] === r.a.id)
                        return i < 0 ? 99 : i
                    })(p) -
                        ((r?: any) => {
                            const i = LANES.findIndex((l?: any) => l[1] === r.a.id)
                            return i < 0 ? 99 : i
                        })(q)
                )
            })
        } else ks.sort((p?: any, q?: any) => (p.a.throw ? 1 : 0) - (q.a.throw ? 1 : 0))
        return sorter(ks)
    }
    const lines: any = []
    function walk(r?: any, level?: any, parentId?: any) {
        const ch = kids(r.a.id),
            subs = (SUBS[r.a.id] || []).filter((s?: any) => s.start <= liveEnd())
        const me: any = { r, level, parentId, kids: ch.length + (subs.length ? 1 : 0) }
        lines.push(me)
        const start = lines.length
        if (open || !T.collapsed.has(r.a.id)) {
            ch.forEach((c?: any) => walk(c, level + 1, r.a.id))
            if (subs.length) {
                const open = T.subsOpen.has(r.a.id)
                lines.push({
                    subhead: true,
                    level: level + 1,
                    parentId: r.a.id,
                    n: subs.length,
                    open,
                    run: subs.filter((s?: any) => !(s.end && s.end <= liveEnd())).length,
                })
                if (open)
                    subs.forEach((s?: any) =>
                        lines.push({ sub: s, level: level + 2, parentId: r.a.id }),
                    )
            }
        }
        me.desc = lines.length - start
    }
    if (tree) {
        const opRow: any = { op: true, level: 0 }
        lines.push(opRow)
        ;[HUBID, STEWID].forEach((id?: any) => {
            if (data.has(id)) walk(data.get(id), 1, 'op')
        })
        // agents whose parent is not around at this time hang off the operator row
        const reach = (a?: any) => {
            let p = a
            for (let k = 0; k < 8; k++) {
                if (p.up === 'operator') return true
                const q = byName[p.up]
                if (!q || !listed(q)) return false
                p = q
            }
            return false
        }
        vis.filter((a?: any) => !reach(a)).forEach((a?: any) => walk(data.get(a.id), 1, 'op'))
        if (outs.length) {
            lines.push({ grp: 'outside', level: 0 })
            outs.forEach((o?: any) =>
                lines.push({
                    r: data.get(o.id),
                    level: 1,
                    parentId: 'grp:outside',
                    kids: 0,
                    desc: 0,
                }),
            )
        }
    } else {
        let rs: any = [...data.values()]
        rs = sorter(rs)
        SGROUPS.forEach(([k, w, ss]) => {
            const g = rs.filter((r?: any) => ss.includes(r.state))
            if (!g.length) return
            lines.push({ grp: w, gk: k, level: 0 })
            g.forEach((r?: any) =>
                lines.push({ r, level: 1, parentId: null, kids: 0, desc: 0, gk: k }),
            )
        })
    }
    return lines
}
