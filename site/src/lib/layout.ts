// The formation: teams on a grid of one to five columns, the hub above them, each line's route.
// The approved design's code (site/test/reference/view.html), as a module.

import { nodeR } from './marks'
import { laneTitle } from './names'
import { V } from './state'
import { A, HUBID, HUBTHROWS, LANES, OUT, STEWID, byId, byName } from './world'
import { present, offIn, stateNow } from './present'
import { GAPW, OFFLH, boxW, rowX } from './rows'
import { limitHold } from './limits'

export const GAP2 = 80,
    OPR = 20
export let PADX = 88,
    SPINE = 40
export const ZONES: any = [],
    op: any = {}
export const laneOf = (a?: any) => ZONES.find((z?: any) => z.team === a.team)
// A busy day: every box on one grid, each lead on its box's top edge, its
// members in rows of up to three under it, each box as wide and as tall as what it draws (the
// designer). An agent that isn't running is a line in its box, not a bird
// a box's width is the world's, never the screen's: Fit scales the one formation to the canvas,
// so a wider canvas shows it larger, never laid out anew
// a row holds a bird and its lines under it, 8 clear of its rings: a name, and its state; the
// lines a lower row hangs from run RAIL above its birds, under the row above. A lead adds no more
// lines. A row's line runs BUS above its boxes, over the titles on their top edges at every zoom
const ROWD = 112,
    // a box's foot under its last row of birds: their lines and 8 more
    FOOT = 90,
    LEADGAP = 110,
    ROWGAP = 66,
    RAIL = 32,
    BUS = 48
export function layout(nc?: any) {
    V.NCOL = nc
    // one formation on every screen, a phone's at Fit: the scale says how much each bird shows,
    // never the device (the operator, 2026-10-22)
    layoutWide(nc)
}
function zone(
    i: number,
    team: any,
    lead: any,
    x: number,
    y: number,
    w: number,
    h: number,
    row: number,
    cx: number,
    off: string[],
) {
    const prev = ZONES[i] || {}
    ZONES[i] = {
        t: laneTitle(team),
        team,
        x,
        y,
        w,
        h,
        lead,
        row,
        bus: y - BUS,
        cx,
        off,
        lbl: prev.lbl,
        sub: prev.sub,
        offEl: prev.offEl,
    }
}
function layoutWide(nc: number) {
    PADX = 72
    const lanes = LANES.map(([team, lead]: any) => {
            const all = A.filter((a?: any) => a.team === team && a.id !== lead)
            return {
                team,
                lead,
                members: all.filter((a?: any) => !a.throw && present(a)),
                temps: all.filter((a?: any) => a.throw && present(a)),
                gone: all.filter((a?: any) => !present(a)),
                off: all.filter((a?: any) => !a.throw && offIn(a, stateNow(a))),
                get mem() {
                    return this.members.length + this.temps.length
                },
            }
        }),
        rows = Array.from({ length: Math.ceil(lanes.length / nc) }, (_, r) =>
            lanes.slice(r * nc, r * nc + nc),
        ),
        wsOf = rows.map((row) => row.map((l: any) => boxW(l.mem))),
        rowW = (ws: number[]) => ws.reduce((s, w) => s + w, 0) + (ws.length - 1) * GAPW,
        gw = Math.max(...wsOf.map(rowW)),
        gx = PADX + gw / 2
    V.OPX = gx
    V.OPY = 30
    // you above, the hub and the steward side by side under you, the hub's throwaways to its left
    const hy = 98
    Object.assign(byId[HUBID], { x: gx - (byId[STEWID] ? 230 : 80), y: hy })
    if (byId[STEWID]) Object.assign(byId[STEWID], { x: gx + 40, y: hy })
    const [res, ...more] = HUBTHROWS.map((id) => byId[id])
    if (res) Object.assign(res, { x: byId[HUBID].x - 240, y: hy })
    more.forEach((b) => Object.assign(b, { x: res.x, y: res.y }))
    let top = hy + 124
    ZONES.length = LANES.length
    rows.forEach((row, r) => {
        const ws = wsOf[r] as number[]
        let x0 = PADX + (gw - rowW(ws)) / 2,
            bottom = top
        row.forEach((l: any, k: number) => {
            const i = r * nc + k,
                w = ws[k] as number,
                cx = x0 + w / 2,
                per = Math.max(1, l.mem),
                y0 = top + LEADGAP
            l.gone.forEach((a?: any) => Object.assign(a, { x: cx, y: top }))
            if (l.lead) Object.assign(byId[l.lead], { x: cx, y: top })
            // its members, then its throwaways, in rows of as many as the box holds
            const birds = [...l.members, ...l.temps]
            birds.forEach((a: any, j: number) => {
                a.x = rowX(cx, j, birds.length, per)
                a.y = y0 + Math.floor(j / per) * ROWD
            })
            const n = Math.ceil(birds.length / per),
                note = l.off.map((a?: any) => {
                    const s = stateNow(a),
                        held = s === 'queued' ? limitHold(a) : null
                    return (
                        a.n +
                        (s === 'exited'
                            ? ''
                            : ` (${held ?? (s === 'notstarted' ? 'not started' : s)})`)
                    )
                }),
                // as tall as the rows it draws, and one line for who isn't running
                h = (n ? LEADGAP + (n - 1) * ROWD + FOOT : 92) + (note.length ? OFFLH + 14 : 0)
            zone(i, l.team, l.lead, x0, top, w, h, r, cx, note)
            ZONES[i].hold =
                l.off
                    .map((a?: any) => (stateNow(a) === 'queued' ? limitHold(a) : null))
                    .find(Boolean) ?? null
            bottom = Math.max(bottom, top + h)
            x0 += w + GAPW
        })
        top = bottom + ROWGAP
    })
    A.forEach((a?: any) => (a.side = a.big || a.id === HUBID || a.id === STEWID))
    // the line to the rows below runs down the boxes' left, 24 out
    SPINE = Math.min(...ZONES.map((z?: any) => z.x)) - 24
    routes()
}
function routes() {
    const o = byId[HUBID],
        // a project with no box has no bus: only its hub is drawn, and nothing runs to a bus
        bus0 = ZONES[0]?.bus ?? 0
    // from the hub down to a team's bus point: straight down for the first row, by the left-hand spine for the rows below
    const toBus = (z?: any) =>
        z.row === 0
            ? [
                  [o.x, o.y + nodeR(o) + 2],
                  [o.x, z.bus],
              ]
            : [
                  [o.x, o.y + nodeR(o) + 2],
                  [o.x, bus0],
                  [SPINE, bus0],
                  [SPINE, z.bus],
              ]
    ZONES.forEach((z?: any) => {
        z.port = null
        z.portPath = null
        if (!z.lead) {
            z.port = [z.cx, z.y + 80]
            z.portPath = toBus(z).concat([[z.cx, z.bus], z.port])
        }
    })
    A.forEach((a?: any) => {
        let pts: any
        if (a.up === 'operator') {
            // down from you, then across: your name stands beside you, clear of every line
            const my = (V.OPY + a.y) / 2
            pts =
                a.x === V.OPX
                    ? [
                          [V.OPX, V.OPY + OPR + 2],
                          [V.OPX, a.y - nodeR(a) - 6],
                      ]
                    : [
                          [V.OPX, V.OPY + OPR + 2],
                          [V.OPX, my],
                          [a.x, my],
                          [a.x, a.y - nodeR(a) - 6],
                      ]
        } else {
            const p = byName[a.up],
                z = laneOf(a)
            if (a.role === 'lead')
                pts = toBus(z).concat([
                    [a.x, z.bus],
                    [a.x, a.y - nodeR(a) - 6],
                ])
            else if (a.team === 'hub' && a.throw)
                pts = [
                    [p.x - nodeR(p) - 4, p.y],
                    [a.x + nodeR(a) + 6, a.y],
                ]
            else {
                const cx = z.cx,
                    rail = z.y + LEADGAP - RAIL,
                    first = a.y < z.y + LEADGAP + ROWD / 2,
                    ry = p.role === 'lead' && first ? rail : a.y - RAIL,
                    out = p.x < cx ? -1 : 1
                // the lead's name stands under it, so its members hang from a rail below the name;
                // a lower row's line comes down a gutter of the box, clear of the birds above, and
                // leaves a parent on its outer side
                let from: any,
                    vx = cx
                if (p.role === 'lead' && first) from = [[cx, rail]]
                else if (p.role === 'lead') {
                    vx = z.x + 40
                    from = [
                        [cx, rail],
                        [vx, rail],
                    ]
                } else if (p.id === HUBID) from = [z.port]
                else {
                    vx = out < 0 ? z.x + 40 : z.x + z.w - 40
                    from = [
                        [p.x + out * (nodeR(p) + 4), p.y + 10],
                        [vx, p.y + 10],
                    ]
                }
                pts =
                    a.x === vx
                        ? from.concat([[vx, a.y - nodeR(a) - 6]])
                        : from.concat([
                              [vx, ry],
                              [a.x, ry],
                              [a.x, a.y - nodeR(a) - 6],
                          ])
            }
        }
        V.ROUTE[a.id] = pts
    })
    outsideChip()
}
// the sessions outside the roster are one chip on the hub's row, past the steward's name,
// "N other sessions ›"; a message to one of them ends at the chip
export const CHIPW = 210
function outsideChip() {
    const by = byId[STEWID] || byId[HUBID],
        x = by.x + 210,
        y = by.y
    V.OUTZ = {
        ...(V.OUTZ || {}),
        t: 'outside the fleet',
        team: 'outside',
        x,
        y: y - 16,
        w: CHIPW,
        h: 32,
        cx: x + CHIPW / 2,
        chipOnly: true,
    }
    OUT.forEach((o?: any) => Object.assign(o, { x, y }))
    // the fleet as drawn, which Fit frames: you, the hub's row and every box, from the
    // spine to the last box or the chip, and 24 units round it
    const hub = byId[HUBID],
        res = HUBTHROWS[0] ? byId[HUBTHROWS[0]] : null,
        l = Math.min(SPINE, hub.x - nodeR(hub), res ? res.x - 60 : Infinity),
        r = Math.max(...ZONES.map((z?: any) => z.x + z.w), OUT.length ? x + CHIPW : by.x + 160),
        t = V.OPY - OPR - 4,
        b = Math.max(...ZONES.map((z?: any) => z.y + z.h), y + 16)
    V.BOX = { x: l - 24, y: t - 24, w: r - l + 48, h: b - t + 48 }
}
