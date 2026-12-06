// The projects home: the machine, needs you across projects, each project, the planner. The
// approved design's code (site/test/reference/view.html), as a module.

import { joinM, markup } from './html'
import { footLine } from './honest'
import { $ } from './els'
import {
    A,
    ACCTS,
    HOME,
    HOMENEEDS,
    MACHINE,
    MIX,
    PROFILES,
    PROJ,
    PROJECTS,
    ROLEOF,
    ROLES,
    RUNNING,
} from './world'
import { homeHref, projHref } from './links'
import { dupLine, fmtMB, mcpDup } from './res'
import { fmt, visible } from './common'
import { mwhen } from './time'
import { put } from './dom'
import { winLabel } from './traffic'

export const sparkPts = (v?: any) => {
    const m = Math.max(6, ...v)
    return v
        .map(
            (x?: any, i?: any) =>
                `${(i * (80 / (v.length - 1))).toFixed(1)},${(18 - (x / m) * 16).toFixed(1)}`,
        )
        .join(' ')
}
export const dot = (p?: any) => (p.failed ? 'bad' : p.needs ? 'attn' : p.work ? 'good' : 'idle')
export const dotWord = (p?: any) =>
    [
        p.failed && `${p.failed} failed of ${p.total}`,
        p.needs && `${p.needs} needs you`,
        p.work ? `${p.work} working` : p.run ? `${p.run} up, all idle` : 'nothing up',
    ]
        .filter(Boolean)
        .join(' · ')
export const meter = (v?: any, max?: any, cls?: any) =>
    markup`<span class="meter ${cls || ''}"><i data-css="width:${Math.min(100, (v / max) * 100).toFixed(1)}%"></i></span>`
export let profile = 'mini64',
    customGB = 48
export function renderHome() {
    const box = $('home'),
        keep = box.scrollTop,
        ps = PROJECTS,
        CAP = 24,
        runT = ps.reduce((s?: any, p?: any) => s + p.run, 0)
    const memAgents = ps.reduce((s?: any, p?: any) => s + p.mem, 0),
        usedMB = memAgents + MACHINE.osGB * 1024,
        totMB = MACHINE.ramGB * 1024,
        freeMB = Math.max(300, totMB - usedMB),
        press = usedMB / totMB > 0.85 ? 'high' : usedMB / totMB > 0.7 ? 'elevated' : 'normal'
    const cpuT = ps.reduce((s?: any, p?: any) => s + p.cpu, 0),
        cpuPct = (cpuT / (MACHINE.cores * 100)) * 100
    const over = ACCTS.filter((a?: any) => a.h5 >= 90 || a.wk >= 90 || (a.sc && a.sc.wk >= 90))
    // the scoped window the answer says binds names itself, "86% · opus week" (#3384); the mirror sets sc only then
    const bind = (a: { h5: number; sc?: { n: string; wk: number } }) =>
        a.sc ? { p: a.sc.wk, w: `${a.sc.wk}% · ${a.sc.n} week` } : { p: a.h5, w: `${a.h5}%` }
    const tile = (label?: any, value?: any, unit?: any, viz?: any, note?: any, src?: any) =>
        markup`<div class="mtile" data-tip="${label}|${src || 'process table · sampled by skein'}"><span class="ml">${label}</span><span class="mv"><b>${value}</b>${unit ? markup` <span class="mu">${unit}</span>` : ''}</span>${viz || ''}${note ? markup`<span class="mn">${note}</span>` : ''}</div>`
    const strip = markup`<div class="mstrip" role="group" aria-label="This machine">
      ${tile('Agents running', `${runT} of ${CAP}`, 'machine cap', meter(runT, CAP, runT / CAP > 0.85 ? 'attn' : ''), `${ps.length} projects`)}
      ${tile(
          'Accounts',
          over.length ? `${over.length} over 90%` : 'all under 90%',
          '',
          markup`<span class="accm">${ACCTS.map((a?: any) => {
              const b = bind(a)
              return markup`<span class="am"><span>${a.n.replace('claude:', '')}</span>${meter(b.p, 100, b.p >= 90 ? 'bad' : b.p >= 80 ? 'attn' : '')}<b class="nw">${b.w}</b></span>`
          })}</span>`,
          ACCTS.some((a) => a.sc)
              ? '5-hour use, or a model’s week where that is higher, shared by every project'
              : '5-hour use, shared by every project',
      )}
    </div>`
    // needs you, across every project: one row each, straight into the agent
    const nd = HOMENEEDS
    const needsList = nd.length
        ? markup`<div class="twrap"><table class="otable nlist"><thead><tr><th scope="col">Project</th><th scope="col">Agent</th><th scope="col">What</th><th scope="col" class="num">Since</th><th scope="col">Action</th></tr></thead><tbody>${nd.map(
              (x?: any) => {
                  const a = x.id ? { n: x.title } : null
                  const since = a ? mwhen(x.since) : '—'
                  return markup`<tr class="trow"><td><span class="pdot ${x.k === 'bad' ? 'bad' : 'attn'}" aria-hidden="true"></span>${x.p}</td><td class="tn"><span class="who">${a ? a.n : x.acct || 'account'}</span></td><td class="nwhat" data-tip="${x.b}|${x.t}"><b class="${x.k === 'bad' ? 'sidec' : 'warnt'}">${x.b.replace(a ? a.n + ' ' : '', '')}</b> · ${x.t}</td><td class="num${a ? ' when' : ''}">${since}</td><td>${a ? markup`<a class="btn" href="${projHref(x.p, x.id)}">Open</a>` : markup`<a class="btn" href="${projHref(x.p)}">Open</a>`}</td></tr>`
              },
          )}</tbody></table></div>`
        : markup`<p class="ok">Nothing needs you, in any project.</p>`
    if (!ps.length) {
        put(
            box,
            markup`${markup`<div class="hwrap">${strip}<section class="empty"><h2>No projects yet</h2><p class="note">skein lists the projects it knows about. Run <code>skein init</code> in a repository to add one, then <code>skein view</code> there.</p></section>${HOMEFOOT}</div>`}`,
        )
        return
    }
    const wide = innerWidth >= 700
    const rows = wide
        ? markup`<div class="twrap"><table class="otable ptable"><thead><tr><th scope="col">Status</th><th scope="col">Project</th><th scope="col">Phase</th><th scope="col" class="num">Agents</th><th scope="col" class="num">Up</th><th scope="col" class="num">Working</th><th scope="col" class="num">Needs you</th><th scope="col" class="num">Failed</th><th scope="col" class="num" title="Summed over its processes; 100% is one core">CPU</th><th scope="col">Heartbeat</th><th scope="col" class="num">Tokens today</th><th scope="col" class="num">Last activity</th><th scope="col">Account</th></tr></thead><tbody>${ps.map((p?: any) => markup`<tr class="trow prow ${p.work ? '' : 'dimrow'}" tabindex="0" data-proj="${p.id}"><td><span class="pdot ${dot(p)}" aria-hidden="true"></span>${dotWord(p)}</td><td><a class="tn" href="${projHref(p.id)}">${p.id}</a></td><td>${p.phase}</td><td class="num">${p.total}</td><td class="num">${p.run}</td><td class="num">${p.work}</td><td class="num">${p.needs ? markup`<b class="warnt">${p.needs}</b>` : '0'}</td><td class="num">${p.failed ? markup`<b class="sidec">${p.failed}</b>` : '0'}</td><td class="num">${p.cpu.toFixed(0)}%</td><td><svg class="pspark" viewBox="0 0 80 20" aria-label="heartbeat"><polyline fill="none" stroke="var(--good)" stroke-width="1.5" points="${sparkPts(p.spark)}"/></svg></td><td class="num">${fmt(p.tokens)}</td><td class="num">${mwhen(p.last)}</td><td>${p.acct}</td></tr>`)}</tbody></table></div>`
        : markup`<div class="pcards">${ps.map((p?: any) => markup`<a class="pcard ${p.work ? '' : 'dimrow'}" href="${projHref(p.id)}"><span class="pc1"><span class="pdot ${dot(p)}" aria-hidden="true"></span><b>${p.id}</b><span class="note">${p.phase}</span></span><span class="pc2">${dotWord(p)}</span><span class="pc2"><span><b>${p.run}/${p.total}</b> up</span><span><b>${p.cpu.toFixed(0)}%</b> CPU</span></span><span class="pc2"><svg class="pspark" viewBox="0 0 80 20" aria-hidden="true"><polyline fill="none" stroke="var(--good)" stroke-width="1.5" points="${sparkPts(p.spark)}"/></svg><span>${fmt(p.tokens)} tokens today · last ${mwhen(p.last)} · ${p.acct}</span></span></a>`)}</div>`
    // capacity: what fits, from the observed footprint per role (average and p95 over the window)
    const rs: any = ROLES,
        mix: any = MIX ?? { hub: 0, lead: 0, service: 0, throwaway: 0 }
    if (!MIX)
        A.filter((a?: any) => visible(a) && RUNNING.has(a.s) && !a.out).forEach(
            (a?: any) => mix[ROLEOF(a)]++,
        )
    const mixN = Object.values(mix).reduce((s?: any, x?: any) => s + x, 0) || 1,
        mixP95 =
            (Object.entries(mix).reduce((s: any, [k, n]: any) => s + n * rs[k].p95, 0) as number) /
            (mixN as number)
    const RESERVE = 4,
        HEAD = 0.15
    const fitsHere = Math.max(
        0,
        Math.floor((totMB * (1 - HEAD) - MACHINE.osGB * 1024 - memAgents) / Math.max(1, mixP95)),
    )
    const tgGB =
            profile === 'custom'
                ? customGB
                : (PROFILES.find((x?: any) => x[0] === profile)?.[2] ?? 0),
        capMB = tgGB * 1024 * (1 - HEAD) - RESERVE * 1024
    let acc = 0
    const fitList = ps.map((p?: any) => {
        acc += p.memP95
        return { p, fits: acc <= capMB, acc }
    })
    const capacity = markup`<section class="capacity" aria-label="Capacity"><h2 class="htitle">Capacity</h2><div class="capgrid">
      <div class="capcol"><h3>This machine, ${MACHINE.ramGB} GB</h3>
        <div class="row"><span>used</span><span>${(usedMB / 1024).toFixed(1)} GB (agents ${fmtMB(memAgents)} · macOS and apps ${MACHINE.osGB} GB)</span></div><div class="row"><span>free</span><span>${(freeMB / 1024).toFixed(1)} GB · swap ${MACHINE.swapGB} GB</span></div><div class="row"><span>memory pressure</span><span>${press}</span></div><div class="row"><span>CPU load</span><span>${cpuPct.toFixed(0)}% of ${MACHINE.cores} cores</span></div>
        <p class="capbig">Fits about <b>${fitsHere}</b> more agents of the current mix</p></div>
      <div class="capcol"><h3>On a target machine</h3><label class="tsel">Machine, from machine.toml <select data-profile>${PROFILES.map(([k, l]: any) => markup`<option value="${k}" ${profile === k ? 'selected' : ''}>${l}</option>`)}</select></label>${profile === 'custom' ? markup`<label class="tsel">Size, GB <input type="number" min="8" max="512" step="8" value="${customGB}" data-custom></label>` : ''}
        <p class="capbig">${tgGB} GB: room for <b>${(capMB / 1024).toFixed(1)} GB</b> of agents</p>
        <div class="row"><span>agents of one role</span><span>${joinM(
            ['hub', 'lead', 'service', 'throwaway'].map(
                (k?: any) => `${Math.max(0, Math.floor(capMB / Math.max(1, rs[k].p95)))} ${k}`,
            ),
            ' · ',
        )}</span></div>
        <div class="row"><span>agents of the current mix</span><span>${Math.max(0, Math.floor(capMB / Math.max(1, mixP95)))}</span></div>
        <ul class="fits">${fitList.map((f?: any) => markup`<li class="${f.fits ? 'ok' : 'no'}"><b>${f.fits ? 'fits' : 'does not fit'}</b> ${f.p.id} · p95 ${fmtMB(f.p.memP95)} · running total ${fmtMB(f.acc)}</li>`)}</ul></div>
      <div class="capcol"><h3>Duplicated MCP servers</h3>${mcpDup().length ? markup`<ul class="fits">${mcpDup().map((x?: any) => markup`<li data-tip="${x.n} MCP|${x.count} processes · process table|now">${dupLine(x)}</li>`)}</ul>` : markup`<p class="note">No server runs more than once.</p>`}</div>
      <div class="capcol"><h3>Observed footprint per agent, the last ${winLabel()}</h3><table class="otable ftab"><thead><tr><th scope="col">Role</th><th scope="col" class="num">Average</th><th scope="col" class="num">p95</th><th scope="col" class="num">Up now</th></tr></thead><tbody>${['hub', 'lead', 'service', 'throwaway'].map((k?: any) => markup`<tr><td>${k}</td><td class="num" data-tip="${k} footprint, average|${rs[k].n} samples · process table">${rs[k].n ? fmtMB(rs[k].avg) : '—'}</td><td class="num" data-tip="${k} footprint, p95|${rs[k].n} samples · process table">${rs[k].n ? fmtMB(rs[k].p95) : '—'}</td><td class="num">${mix[k]}</td></tr>`)}</tbody></table>
        <p class="note">Assumptions: macOS and apps keep ${RESERVE} GB on a target machine (${MACHINE.osGB} GB measured on this one), ${Math.round(HEAD * 100)}% headroom, each agent at its role’s p95 (claude, its MCP servers, which run once per session, and its shells). Other projects’ figures are their own p95. Source: the process table (ps / proc_pid_rusage), sampled by skein; v1 keeps samples only while skein runs.</p></div>
    </div></section>`
    put(
        box,
        markup`${markup`<div class="hwrap">${strip}<section><h2 class="htitle">Needs you</h2>${needsList}</section><section><h2 class="htitle">Projects <span class="note">needs you first, then by activity</span></h2>${rows}</section>${capacity}${HOMEFOOT}</div>`}`,
    )
    box.scrollTop = keep
    box.querySelectorAll('tr.prow').forEach((tr?: any) => {
        tr.onclick = (e?: any) => {
            if (!e.target.closest('a')) location.href = projHref(tr.dataset.proj)
        }
        tr.onkeydown = (e?: any) => {
            if (e.key === 'Enter') location.href = projHref(tr.dataset.proj)
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault()
                const all: any = [...box.querySelectorAll('tr.prow')],
                    i = all.indexOf(tr),
                    nx = all[i + (e.key === 'ArrowDown' ? 1 : -1)]
                if (nx) nx.focus()
            }
        }
    })
    box.querySelectorAll('[data-profile]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                profile = x.value
                renderHome()
            }),
    )
    box.querySelectorAll('[data-custom]').forEach(
        (x?: any) =>
            (x.onchange = () => {
                customGB = Math.max(8, Math.min(512, +x.value || 48))
                renderHome()
            }),
    )
}
export const HOMEFOOT = markup`<p class="lfoot">${footLine("Mock-up · example data · read from Claude's own files, no database (v1).")} <code>skein view</code> inside a project opens that project; outside one, or with <code>--all</code>, it opens this list.</p>`
export function projPop() {
    const ps = PROJECTS
    put(
        $('projlist'),
        markup`<li><a class="plink" href="${homeHref()}"><b>‹ All projects</b></a></li>${ps.map((p?: any) => markup`<li><a class="plink ${p.id === PROJ && !HOME ? 'cur' : ''}" href="${projHref(p.id)}"><span class="pdot ${dot(p)}" aria-hidden="true"></span><b>${p.id}</b><span class="note">${p.run}/${p.total} running · ${dotWord(p)}</span></a></li>`)}`,
    )
}
