// What each agent costs the machine: its samples, the project's sums, duplicated MCP servers. The
// approved design's code (site/test/reference/view.html), as a module.

import {
    A,
    DUPS,
    HOME,
    MACHINE,
    PORTS,
    ROLEOF,
    RUNNING,
    diskMB,
    netKB,
    resAt,
    sampled,
} from './world'
import { AtT, atT, liveEnd } from './common'
import { W, winLabel } from './traffic'
import { joinM, markup, ur } from './html'
import { V } from './state'
import { spark } from './agent-parts'

/** Why the page has no reading of an agent's resources, outside the example data. */
export const noSamples = (): string => 'the process table did not give it'
export const resSeries = (a?: any, from?: any, to?: any, n?: any) =>
    Array.from({ length: n }, (_?: any, i?: any) =>
        resAt(a, Math.round(from + ((to - from) * i) / (n - 1))),
    )
export const fmtMB = (mb?: any) =>
    mb >= 1024 ? `${(mb / 1024).toFixed(1)} GB` : `${Math.round(mb)} MB`
export const p95 = (v?: any) => {
    if (!v.length) return 0
    const s = v.slice().sort((p?: any, q?: any) => p - q)
    return s[Math.min(s.length - 1, Math.floor(s.length * 0.95))]
}
export function projectRes() {
    const end = liveEnd(),
        from = Math.max(0, end - W()),
        n = 24
    const tot = Array(n).fill(0),
        cpu = Array(n).fill(0),
        byRole: any = { hub: 0, lead: 0, service: 0, throwaway: 0 }
    A.forEach((a?: any) => {
        if (a.out) return
        resSeries(a, from, end, n).forEach((r?: any, i?: any) => {
            tot[i] += r.mem
            cpu[i] += r.cpu
        })
        byRole[ROLEOF(a)] += resAt(a, end).mem
    })
    return {
        mem: tot[n - 1],
        memPeak: Math.max(...tot),
        cpu: cpu[n - 1],
        cpuPeak: Math.max(...cpu),
        memSeries: tot,
        cpuSeries: cpu,
        byRole,
    }
}
export const miniSpark = (v?: any, w?: any, h?: any, c?: any) => {
    const m = Math.max(1, ...v)
    return markup`<svg class="mspark" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" aria-hidden="true"><polyline fill="none" stroke="${c || 'var(--action)'}" stroke-width="1.5" vector-effect="non-scaling-stroke" points="${joinM(
        v.map(
            (x?: any, i?: any) =>
                `${((i * w) / (v.length - 1)).toFixed(1)},${(h - 1 - (x / m) * (h - 2)).toFixed(1)}`,
        ),
        ' ',
    )}"/></svg>`
}
export function mcpDup(): any[] {
    // the home has no samples of its own: the planner's answer
    if (HOME) return DUPS
    const end = liveEnd(),
        by: any = {}
    A.forEach((a?: any) => {
        resAt(a, end)
            .procs.filter((p?: any) => p.kind === 'mcp')
            .forEach((p?: any) => {
                const n = p.name.replace(' MCP server', '')
                by[n] = by[n] || { n, count: 0, mb: 0, max: 0 }
                by[n].count++
                by[n].mb += p.mem
                by[n].max = Math.max(by[n].max, p.mem)
            })
    })
    return Object.values(by)
        .filter((x?: any) => x.count > 1)
        .map((x?: any) => ({ ...x, save: x.mb - x.max }))
        .sort((p?: any, q?: any) => q.save - p.save)
}
export const dupLine = (x?: any) =>
    `${x.n} MCP runs ${x.count} times (≈ ${fmtMB(x.mb)}); one shared server would save ≈ ${fmtMB(x.save)}`
export function resHTML(a?: any) {
    if (!a.out && a.s === 'unknown')
        return markup`<p class="note" data-tip="Resources|unread: the record could not be read">Resources are unread at this time: the record could not be read. Nothing here is shown as zero.</p>`
    if (a.out)
        return markup`<p class="note">An outside session: its process is not on this machine’s skein roster.</p>`
    const end = liveEnd(),
        from = Math.max(0, end - W()),
        r = resAt(a, end),
        ser = resSeries(a, from, end, 30)
    // unread is said only once a read was tried, the samples' or its own answer's
    if (r.unread)
        return RUNNING.has(a.s)
            ? !sampled() && !a.detail
                ? ''
                : markup`<p class="note" data-tip="Resources|unread: ${noSamples()}">Resources are unread: ${noSamples()}. Nothing here is shown as zero.</p>`
            : markup`<p class="note">Not running at this time.</p>`
    // without samples served, the reading now alone: the trend over the window waits for them
    // and is not drawn
    const now = !sampled(),
        procs = now ? r.procs.slice(0, 10) : r.procs,
        more = r.procs.length - procs.length
    const procRow = (p?: any) =>
        markup`<li><span class="rk">${p.kind === 'claude' ? 'claude' : p.kind === 'mcp' ? 'MCP' : p.kind === 'monitor' ? 'monitor' : p.kind === 'other' ? 'process' : '>_ shell'}</span><span>${p.name}${p.children ? markup` <em class="note">+ ${p.children} child processes</em>` : ''}</span><span class="rs">${p.mem == null ? '—' : fmtMB(p.mem)} · ${p.cpu == null ? '—' : p.cpu}% CPU</span></li>`
    const stats = markup`<div class="blk"><h3>${AtT()}</h3><div class="grid2"><div class="stat" data-tip="CPU|${r.cpu ?? '—'}% of one core (${MACHINE.cores} cores = ${MACHINE.cores * 100}%)"><b>${r.cpu == null ? ur(noSamples()) : `${r.cpu}%`}</b><span>CPU</span></div>${
        // with no footprint read the tile is not drawn: the tree under it lists each process's rss,
        // which is shown, never summed
        r.mem == null
            ? ''
            : markup`<div class="stat" data-tip="Memory|${fmtMB(r.mem)} resident, as Activity Monitor shows it"><b>${fmtMB(r.mem)}</b><span>memory</span></div>`
    }${r.n == null ? '' : markup`<div class="stat" data-tip="Processes|${r.n} · 1 sample now · process table"><b>${r.n}</b><span>processes</span></div>`}${a.diskMB == null ? '' : markup`<div class="stat" data-tip="Disk written|${diskMB(a)} MB · from the worktree (git status + file sizes) · 1 sample"><b>${diskMB(a)} MB</b><span>${V.past ? 'written by its worktree that day' : 'written by its worktree today'}</span></div>`}</div></div>`
    const tree = markup`<div class="blk"><h3>Process tree</h3>${procs.length ? markup`<ul class="rlist">${procs.map(procRow)}</ul>` : markup`<p class="note">Not running at this time.</p>`}${more > 0 ? markup`<p class="note">and ${more} more, smaller</p>` : ''}<p class="note">MCP servers are separate child processes, one set per session, so the same server counts again in every agent that uses it.</p>${(() => {
        const mine = r.procs
            .filter((p?: any) => p.kind === 'mcp')
            .map((p?: any) => p.name.replace(' MCP server', ''))
        const d = mcpDup().filter((x?: any) => mine.includes(x.n))
        return d.length
            ? markup`<ul class="rlist">${d.map((x?: any) => markup`<li><span class="rk">shared?</span><span>${dupLine(x)}</span></li>`)}</ul>`
            : ''
    })()}</div>`
    if (now)
        return markup`${stats}${tree}<p class="note">From the process table (ps / proc_pid_rusage), read now.</p>`
    return markup`${stats}
      <div class="blk"><h3>CPU, the last ${winLabel()}</h3><svg class="spark" data-spark="${joinM(
          ser.map((x?: any) => Math.round(x.cpu)),
          ',',
      )}" data-unit="% CPU" viewBox="0 0 300 40" preserveAspectRatio="none" aria-label="CPU over the window"><polyline fill="none" stroke="var(--action)" stroke-width="1.8" points="${spark(ser.map((x?: any) => x.cpu))}"/></svg></div>
      <div class="blk"><h3>Memory, the last ${winLabel()}</h3><svg class="spark" data-spark="${joinM(
          ser.map((x?: any) => Math.round(x.mem)),
          ',',
      )}" data-unit="MB" viewBox="0 0 300 40" preserveAspectRatio="none" aria-label="Memory over the window"><polyline fill="none" stroke="var(--good)" stroke-width="1.8" points="${spark(ser.map((x?: any) => x.mem))}"/></svg><p class="note">Peak ${fmtMB(Math.max(...ser.map((x?: any) => x.mem)))} · average ${fmtMB(ser.reduce((s?: any, x?: any) => s + x.mem, 0) / ser.length)}</p></div>
      ${tree}
      ${(PORTS[a.id] || []).length ? markup`<div class="blk"><h3>Open ports</h3><p class="note">${joinM(PORTS[a.id] ?? [], ' · ')}</p></div>` : ''}
      ${a.net == null ? '' : markup`<div class="blk"><h3>Network</h3><p class="note">${netKB(a)} KB/s ${atT()}</p></div>`}
      <p class="note">From the process table (ps / proc_pid_rusage), sampled by skein. History is skein’s own samples; in v1 only while skein runs.</p>`
}
