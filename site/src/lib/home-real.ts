// The projects home when the page reads a machine: the design's home (home.ts) in its own
// boxes and words, drawn from /api/v1/projects as the server sent it. A value the server sent
// as null is the dash with the answer's reason, never 0, and nothing of the example data's
// machine, cap or projects is drawn (real mode).

import { $ } from './els'
import { put } from './dom'
import { arr, joinM, markup, ur, type Html, type Value } from './html'
import { RAWHOME } from './world'
import { mwhen, toM } from './time'
import { fmtBytes, fmtPct } from './units'
import { footLine, shown, why } from './honest'
import { accountName, cswapDown, noSwitcher, tileBinding } from './limits'
import { projHref } from './links'
import { capacityReal } from './capacity-real'
import { region } from './regions'
import { got } from './state'
import { ans } from './load'
import { copyHTML, wireCopy } from './agent-parts'
import { slotsUnread } from './slots'
import type { Home, Layout, ProjectSummary } from './types'

const meter = (v: number, max: number, cls = ''): Html =>
    markup`<span class="meter ${cls}"><i data-css="width:${Math.min(100, (v / max) * 100).toFixed(1)}%"></i></span>`
const tile = (
    label: string,
    value: Value,
    unit: Value,
    viz: Value,
    note: Value,
    src: string,
): Html =>
    markup`<div class="mtile" data-tip="${label}|${src}"><span class="ml">${label}</span><span class="mv"><b>${value}</b>${unit ? markup` <span class="mu">${unit}</span>` : ''}</span>${viz || ''}${note ? markup`<span class="mn">${note}</span>` : ''}</div>`
const spark = (v: number[]): Html => {
    const m = Math.max(1, ...v)
    const pts = v.map(
        (x, i) =>
            `${((i * 120) / Math.max(1, v.length - 1)).toFixed(1)},${(23 - (x / m) * 22).toFixed(1)}`,
    )
    return markup`<svg class="mspark" viewBox="0 0 120 24" preserveAspectRatio="none" aria-hidden="true"><polyline fill="none" stroke="var(--action)" stroke-width="1.5" vector-effect="non-scaling-stroke" points="${joinM(pts, ' ')}"/></svg>`
}

function strip(h: Home): Html {
    const m = h.machine
    const r = (w: string): string => why(h.unread, w)
    const run = m.cap != null ? meter(m.running, m.cap, m.running / m.cap > 0.85 ? 'attn' : '') : ''
    // with no machine.toml there is no machine cap, so the count stands alone, with no bar to
    // fill; one that doesn't read is unread, with its reason
    const running =
        m.config === 'none'
            ? `${m.running}`
            : m.cap != null
              ? `${m.running} of ${m.cap}`
              : markup`${m.running} of ${ur(m.config === 'unread' ? r('machine.toml') : 'machine.toml sets no cap')}`
    // a card whose figure the server does not serve is not drawn at all: the machine's CPU waits
    // for the sampler, and its memory in use is read on Linux only
    const cpu = markup`${Math.round(m.cpuPct ?? 0)}`
    const used = markup`${fmtBytes(m.usedBytes ?? 0).replace(/ [KMG]?B$/, '')}`
    const free = fmtBytes(Math.max(0, m.ramBytes - (m.usedBytes ?? 0)))
    // the switcher unread says so in words on every account, never a dash or a 0
    const down = cswapDown()
    const accts = arr(arr(h.accounts)).map((a) => {
        const b = tileBinding(a)
        const cls =
            b.pct == null ? '' : b.pct >= 100 ? 'bad' : b.pct >= (h.switchPct ?? 90) ? 'attn' : ''
        return markup`<span class="am" data-tip="${accountName(a)}|${b.which} limit${b.reset ? ', resets ' + b.reset : ''}"><span>${a.name}</span>${meter(b.pct ?? 0, 100, cls)}<b class="nw">${b.pct == null ? (down ? markup`<span class="rd">unread</span>` : ur(why(h.unread, a.name))) : markup`${fmtPct(b.pct)} · ${b.which}`}</b></span>`
    })
    const line = h.switchPct ?? 90
    const over = arr(arr(h.accounts)).filter((a) => (tileBinding(a).pct ?? 0) >= line).length
    return markup`<div class="mstrip" role="group" aria-label="This machine">
      ${tile('Agents running', running, m.config === 'none' ? 'running' : 'machine cap', run, markup`${arr(arr(h.projects)).length} project${arr(arr(h.projects)).length === 1 ? '' : 's'}${slotsUnread(m, h.unread)}`, 'the registry')}
      ${m.cpuPct == null ? '' : tile('CPU load', cpu, `% of ${m.cores} cores`, m.cpuSeries?.length ? spark(m.cpuSeries) : '', '', 'process table · sampled by skein')}
      ${m.usedBytes == null ? '' : tile('Memory', used, `of ${fmtBytes(m.ramBytes)} used`, meter(m.usedBytes, m.ramBytes, m.pressure !== 'normal' ? 'attn' : ''), markup`${free} free · swap ${shown(m.swapBytes, fmtBytes, r('swap'))} · pressure ${m.pressure || ur(r('pressure'))}`, 'the machine')}
      ${acctTile(h, over, line, accts)}
    </div>`
}

// no switcher is said in words, calmly: there is nothing to read; one that can't be read is
// red, since every start is refused until it reads (R4)
function acctTile(h: Home, over: number, line: number, accts: Html[]): Html {
    const NOTE = 'the higher of the 5-hour and the weekly limit',
        SRC = 'the account switcher'
    if (noSwitcher())
        return tile('Accounts', 'none', '', '', 'no account switcher on this machine', SRC)
    const down = cswapDown()
    if (down)
        return tile(
            'Accounts',
            markup`<span class="bad">unread</span>`,
            '',
            markup`<span class="accm">${accts}</span>`,
            markup`<span class="bad">cswap can't be read</span>: nothing starts until it reads`,
            SRC,
        )
    if (!arr(arr(h.accounts)).length)
        return tile('Accounts', ur(why(h.unread, 'the accounts')), '', '', NOTE, SRC)
    return tile(
        'Accounts',
        over ? `${over} over ${line}%` : `all under ${line}%`,
        '',
        markup`<span class="accm">${accts}</span>`,
        NOTE,
        SRC,
    )
}

function needsList(h: Home): Html {
    if (!arr(arr(h.needsYou)).length)
        return markup`<p class="ok">Nothing needs you, in any project.</p>`
    const rows = arr(arr(h.needsYou)).map((n) => {
        const who = n.title || n.agent || '—'
        const head = n.headline || n.what
        const since = toM(n.since)
        const href = n.project ? projHref(n.project, n.agent) : ''
        return markup`<tr class="trow"><td><span class="pdot ${n.kind === 'failed' ? 'bad' : 'attn'}" aria-hidden="true"></span>${n.project || 'this machine'}</td><td class="tn"><span class="who">${who}</span></td><td class="nwhat" data-tip="${head}|${n.what}"><b class="${n.kind === 'failed' ? 'sidec' : 'warnt'}">${head}</b>${n.headline && n.what !== n.headline ? markup` · ${n.what}` : ''}</td><td class="num${since == null ? '' : ' when'}">${since == null ? ur('no time read') : mwhen(since)}</td><td>${href ? markup`<a class="btn" href="${href}">Open</a>` : ''}</td></tr>`
    })
    return markup`<div class="twrap"><table class="otable nlist"><thead><tr><th scope="col">Project</th><th scope="col">Who</th><th scope="col">What</th><th scope="col" class="num">Since</th><th scope="col">Action</th></tr></thead><tbody>${rows}</tbody></table></div>`
}

const word = (p: ProjectSummary): string =>
    [
        p.failed && `${p.failed} failed of ${p.total}`,
        p.needsYou && `${p.needsYou} needs you`,
        p.working ? `${p.working} working` : p.running ? `${p.running} up` : 'nothing up',
    ]
        .filter(Boolean)
        .join(' · ')
const dot = (p: ProjectSummary): string =>
    p.failed ? 'bad' : p.needsYou ? 'attn' : p.working ? 'good' : 'idle'

const PCOLS = markup`<th scope="col">Status</th><th scope="col">Project</th><th scope="col">Phase</th><th scope="col" class="num">Agents</th><th scope="col" class="num">Up</th><th scope="col" class="num">Working</th><th scope="col" class="num">Needs you</th><th scope="col" class="num">Failed</th><th scope="col" class="num">CPU</th><th scope="col" class="num">Tokens today</th><th scope="col" class="num">Last activity</th><th scope="col">Account</th>`

function projects(h: Home): Html {
    const r = 'the machine is not sampled'
    const cells = (p: ProjectSummary): Value[] => [
        markup`<td><span class="pdot ${dot(p)}" aria-hidden="true"></span>${word(p)}</td>`,
        markup`<td><a class="tn" href="${projHref(p.name)}">${p.name}</a></td>`,
        markup`<td>${shown(p.phase, (x) => x.name, why(h.unread, `${p.name}'s phase`))}</td>`,
        markup`<td class="num">${p.total}</td><td class="num">${p.running}</td><td class="num">${shown(p.working, (x) => x, 'no state read')}</td>`,
        markup`<td class="num">${p.needsYou}</td><td class="num">${p.failed}</td>`,
        markup`<td class="num">${shown(p.resources?.cpuMean, (x) => fmtPct(x), r)}</td>`,
        markup`<td class="num">${shown(p.tokensToday, (x) => x.toLocaleString('en-GB'), 'no transcript read')}</td>`,
        markup`<td class="num">${shown(toM(p.lastActivity), mwhen, 'no activity read')}</td>`,
        markup`<td>${arr(p.accounts).length ? joinM(arr(p.accounts), ', ') : ur('no account read')}</td>`,
    ]
    return markup`<div class="twrap"><table class="otable ptable"><thead><tr>${PCOLS}</tr></thead><tbody>${arr(arr(h.projects)).map((p) => markup`<tr class="trow prow" tabindex="0" data-proj="${p.name}">${cells(p)}</tr>`)}</tbody></table></div>`
}

type Focus = { proj: string; link: boolean } | null
const focusIn = (box: HTMLElement): Focus => {
    const ae = document.activeElement
    const proj =
        ae instanceof HTMLElement && box.contains(ae)
            ? ae.closest<HTMLElement>('tr.prow')?.dataset['proj']
            : undefined
    return proj == null ? null : { proj, link: ae instanceof HTMLAnchorElement }
}

// each project's row opens its page, by click or Enter, as the design's home does (home.ts);
// the arrows move between rows. The home is drawn again on every answer, so the row, or its
// link, that had the focus gets it back.
function rowsOpen(box: HTMLElement, had: Focus): void {
    const rows = [...box.querySelectorAll<HTMLElement>('tr.prow')]
    for (const tr of rows) {
        const go = (): void => {
            location.href = projHref(tr.dataset['proj'] ?? '')
        }
        tr.onclick = (e) => {
            if (!(e.target as Element).closest('a')) go()
        }
        tr.onkeydown = (e) => {
            if (e.key === 'Enter' && e.target === tr) go()
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault()
                rows[rows.indexOf(tr) + (e.key === 'ArrowDown' ? 1 : -1)]?.focus()
            }
        }
        if (had && tr.dataset['proj'] === had.proj)
            (had.link ? (tr.querySelector<HTMLElement>('a') ?? tr) : tr).focus()
    }
}

// no machine.toml is nothing wrong: skein takes its defaults, said calmly, in slate
const noConfig = (m: { config: string; configFile: string }): Html =>
    m.config === 'none'
        ? markup`<div class="mnote" role="note"><p>No <code>machine.toml</code>, so skein takes its defaults: no cap for the machine, so each project's own cap is the limit; no heavy-job slots, so heavy runs aren't queued; and the view on its default address.</p>${copyHTML(m.configFile)}</div>`
        : markup``

// the header while the home reads: all projects, and how many the registry holds
function header(n: number): void {
    $('projname').textContent = 'all projects'
    const sub = document.querySelector('#projbtn .bt > span')
    if (sub) sub.textContent = `skein · ${n} project${n === 1 ? '' : 's'}`
}

// a machine with no project: the two commands that make one appear, to copy
const EMPTY = markup`<section class="empty"><h2>No projects on this machine yet</h2><p class="note">A project shows here once <code>skein setup</code> has registered it. In the repo that holds a project's <code>skein.toml</code>:</p>${copyHTML('skein setup --apply')}<p class="note">No <code>skein.toml</code> yet? <code>skein init</code> writes one, for a single builder or, with <code>--team 3</code>, a lead, a builder and e2e.</p>${copyHTML('skein init --project acme --repo you/acme --apply')}</section>`

const READ = 'reading…'
const RD = markup`<span class="rd">${READ}</span>`
const plural = (n: number, w: string): string => `${n} ${w}${n === 1 ? '' : 's'}`
// the strip as Home will draw it, from what the registry reads at once: the same cards, the
// cap's meter, the accounts by name, and "reading…" where each figure goes
function stripReading(l: Layout, n: number): Html {
    const rows = arr(l.accounts).map(
        (a) =>
            markup`<span class="am"><span>${a}</span>${meter(0, 100)}<b class="nw rd">${READ}</b></span>`,
    )
    return markup`<div class="mstrip" role="group" aria-label="This machine" aria-busy="true">
      ${tile('Agents running', RD, '', l.cap != null ? meter(0, l.cap) : '', plural(n, 'project'), 'the registry')}
      ${l.cpu ? tile('CPU load', RD, '', '', '', 'process table · sampled by skein') : ''}
      ${l.memory ? tile('Memory', RD, '', meter(0, 1), markup`${RD} free · swap ${RD} · pressure ${RD}`, 'the machine') : ''}
      ${tile('Accounts', RD, '', markup`<span class="accm">${rows}</span>`, 'the higher of the 5-hour and the weekly limit', 'the account switcher')}
    </div>`
}

// the home's first read: the registry is one small file, so the projects are named at once,
// each reading, in the boxes, columns and places the answer fills, so nothing moves when it
// lands; no 0, no dash and no shape that guesses
function reading(): Html | null {
    const g = ans.registry
    if (!g || (got['home'] && !['pending', 'slow'].includes(got['home']))) return null
    const n = g.projects.length
    // the projects table's own columns, each project named and the rest reading
    const rows = g.projects.map(
        (p) =>
            markup`<tr class="trow prow"><td><span class="note">${READ}</span></td><td><b class="tn">${p.name}</b></td>${Array.from({ length: 10 }, () => markup`<td></td>`)}</tr>`,
    )
    // a registry with no project is the empty home's own card at once: Home reads the same list
    const list = !n
        ? EMPTY
        : markup`<section><h2 class="htitle">Projects <span class="note">needs you first, then by activity</span></h2><div class="twrap"><table class="otable ptable"><thead><tr>${PCOLS}</tr></thead><tbody>${rows}</tbody></table></div></section>`
    // the card stands over the page's foot, out of its flow, so it goes and nothing moves
    const card = markup`<div class="lcard" role="status"><b>Reading ${plural(n, 'project')}</b><p class="note">Their records, Claude's session list, git and the account switcher. The first read can take up to a minute while the machine is busy. Nothing here is a guess, so nothing shows until it's read.</p><div class="ibar" aria-hidden="true"><i></i></div></div>`
    return markup`${stripReading(g.machine, n)}${noConfig(g.machine)}<section><h2 class="htitle">Needs you</h2><p class="ok rd">${READ}</p></section>${list}${capacityReal(true)}${n ? card : ''}`
}

const FOOT = "Mock-up · example data · read from Claude's own files, no database (v1)."

/** Draws the home from the server's answer; the regions not yet answered keep their skeleton. */
export function renderHomeReal(): void {
    const box = $('home')
    const h = RAWHOME as Home | null
    const keep = box.scrollTop
    const had = focusIn(box)
    const foot = markup`<p class="lfoot">${footLine(FOOT)} <code>skein view</code> inside a project opens that project; outside one, or with <code>--all</code>, it opens this list.</p>`
    if (!h) {
        const first = reading()
        // the skeleton gives way to the registry's names, and every section says it is reading,
        // in words: a shape would guess at what comes (the designer)
        if (first) {
            header(arr(ans.registry?.projects).length)
            put(box, markup`<div class="hwrap">${first}${foot}</div>`)
            wireCopy(box)
            // the page ends as far below its foot as the card stands over it, so all of it
            // scrolls clear of the card; nothing above moves (the designer)
            const card = box.querySelector('.lcard') as HTMLElement | null,
                wrap = box.querySelector('.hwrap') as HTMLElement | null
            if (card && wrap)
                wrap.style.paddingBottom = `${card.offsetHeight + 2 * parseFloat(getComputedStyle(card).bottom)}px`
        } else put(box, region('home', markup``))
        return
    }
    const list = arr(arr(h.projects)).length
        ? markup`<section><h2 class="htitle">Projects <span class="note">needs you first, then by activity</span></h2>${projects(h)}</section>`
        : EMPTY
    put(
        box,
        markup`<div class="hwrap">${strip(h)}${noConfig(h.machine)}<section><h2 class="htitle">Needs you</h2>${needsList(h)}</section>${list}${capacityReal()}${foot}</div>`,
    )
    wireCopy(box)
    rowsOpen(box, had)
    box.scrollTop = keep
}
