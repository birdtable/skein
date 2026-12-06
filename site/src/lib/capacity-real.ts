// The home's planner when the page reads a machine: /api/v1/capacity as the server sent it, a
// profile machine.toml declares, its usable memory, what fits, each role's footprint and the
// duplicated MCP servers. Nothing of the example data's machines or defaults.

import { arr, joinM, markup, ur, type Html } from './html'
import { RAWCAP } from './world'
import { fmtBytes, fmtPct } from './units'
import { shown, why } from './honest'
import { region } from './regions'
import { got } from './state'
import type { Capacity } from './types'

/** The planner; while the home's first read is out (reading), its place says so in words. */
export function capacityReal(reading = false): Html {
    const c = RAWCAP as Capacity | null
    // a machine with no machine.toml is a first run, not a failure, and the home's note above
    // already says so: the plan only points up at it
    if (!c && /^404\b[^]*no machine\.toml$/.test(got['capacity'] ?? ''))
        return markup`<section class="capacity" aria-label="Capacity"><h2 class="htitle">Capacity</h2><p class="note">The plan needs machine.toml's <code>[profiles.&lt;name&gt;]</code> (above).</p></section>`
    if (!c && reading)
        return markup`<section class="capacity" aria-label="Capacity"><h2 class="htitle">Capacity</h2><p class="note">reading…</p></section>`
    if (!c) return region('capacity', markup``)
    const r = (w: string): string => why(c.unread, w)
    const p = c.profile
    const profiles = markup`<label class="tsel">Machine, from machine.toml <select data-profile>${arr(arr(c.profiles)).map((x) => markup`<option value="${x.name}" ${x.name === p.name ? 'selected' : ''}>${x.title}</option>`)}</select></label>`
    const roles = arr(arr(c.roles)).map(
        (x) =>
            markup`<tr><td>${x.role}</td><td class="num" data-tip="${x.role}|${x.usage.samples} samples · ${x.usage.source}">${shown(x.usage.memMean, fmtBytes, r('p95'))}</td><td class="num">${shown(x.usage.memP95, fmtBytes, r('p95'))}</td><td class="num">${x.agents}</td></tr>`,
    )
    return markup`<section class="capacity" aria-label="Capacity"><h2 class="htitle">Capacity</h2><div class="capgrid">
      <div class="capcol"><h3>On a target machine</h3>${profiles}
        <div class="row"><span>memory</span><span>${fmtBytes(p.ramBytes)}</span></div>
        <div class="row"><span>kept for macOS and apps</span><span>${p.reserveBytes ? fmtBytes(p.reserveBytes) : ur(r('reserve'))}</span></div>
        <div class="row"><span>headroom</span><span>${fmtPct(p.headroom * 100)}</span></div>
        <p class="capbig">Room for <b>${fmtBytes(c.usableBytes)}</b> of agents${c.cap != null ? markup`, about <b>${c.cap}</b> agents` : ''}</p>
        <div class="row"><span>bound by</span><span>${c.binds === 'unread' ? ur(r('p95')) : c.binds}</span></div></div>
      <div class="capcol"><h3>Agents of one role</h3>${arr(arr(c.fits)).length ? markup`<ul class="fits">${arr(arr(c.fits)).map((f) => markup`<li class="ok"><b>${f.count}</b> ${f.role}</li>`)}</ul>` : markup`<p class="note">${ur(r('p95'))} until a role has a sampled agent.</p>`}</div>
      <div class="capcol"><h3>Duplicated MCP servers</h3>${arr(arr(c.duplicates)).length ? markup`<ul class="fits">${arr(arr(c.duplicates)).map((d) => markup`<li>${d.server} MCP runs ${d.count} times (≈ ${shown(d.bytes, fmtBytes, r('mcp'))}); one shared server would save ≈ ${shown(d.saveBytes, fmtBytes, r('mcp'))}</li>`)}</ul>` : markup`<p class="note">No server runs more than once.</p>`}</div>
      <div class="capcol"><h3>Observed footprint per agent</h3><table class="otable ftab"><thead><tr><th scope="col">Role</th><th scope="col" class="num">Average</th><th scope="col" class="num">p95</th><th scope="col" class="num">Agents</th></tr></thead><tbody>${roles.length ? roles : markup`<tr><td colspan="4">${ur('no role declared')}</td></tr>`}</tbody></table>
        <p class="note">${joinM(
            arr(arr(c.unread)).map((u) => `${u.what}: ${u.why}`),
            ' · ',
        )}</p></div>
    </div></section>`
}
