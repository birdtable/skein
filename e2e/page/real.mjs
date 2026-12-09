// make check's page tests, the half that reads a machine (page/run.mjs runs them): the binary
// over machine.mjs's made-up machine (a registry of acme and tidy, or none), whose readers
// leave memory, CPU and an account unread, at a phone and a PC, light and dark. The page may
// say no mock-up line and no example name, draws the dash (never 0) where the answer had null,
// formats every number, says the empty registry's own words with no example shell before the
// answer, shows each account's binding limit, and keeps its boxes when the answer lands.

import { homedir } from 'node:os'
import { edit } from '../lib/edit.mjs'
import { SERVED, panelSays } from './outside.mjs'

export const SIZES = [
    ['phone', 390, 844],
    ['pc', 1440, 900],
]
export const THEMES = ['light', 'dark']
// what only the example data has: its projects and some of its agents
const DEMO = /northwind|wagtail|Listing Service|Label Service|Inventory Lead|claude:spare/
export const findings = []
const fail = (where, what) => findings.push(`${where}: ${what}`)

// what the page shows, visible text only
const text = (page) => page.evaluate(() => document.body.innerText)

// until waits for what the page draws after an action, by the DOM the check reads next, and not
// for a fixed 300 ms that a loaded box outruns. A page that never draws it is left to the
// check's own message, so the wait ends quietly at its backstop.
const until = (page, fn, arg) => page.waitForFunction(fn, arg, { timeout: 15000 }).catch(() => {})
// drawn reads sel once it holds text, so a read before the draw is never an empty answer. A page
// that never draws it is a finding that names sel.
const drawn = async (page, where, sel, read = (e) => e.innerText) => {
    const there = await page
        .waitForFunction((s) => document.querySelector(s)?.textContent.trim(), sel, { timeout: 15000 })
        .then(() => true)
        .catch(() => (fail(where, `${sel} is never drawn`), false))
    return there ? page.$eval(sel, read) : ''
}
function honest(where, t) {
    if (/mock-up|example data/i.test(t)) fail(where, 'says mock-up or example data')
    const d = t.match(DEMO)
    if (d) fail(where, `shows the example data's ${JSON.stringify(d[0])}`)
    const f = t.match(/\d+\.\d{3,}/)
    if (f) fail(where, `an unformatted number ${f[0]}`)
    if (/\bnull\b|undefined|NaN/.test(t)) fail(where, 'prints null, undefined or NaN')
}

// the skeleton's words against what they are drawn on: WCAG AA, 4.5:1, light and dark
const contrast = (page) =>
    page.evaluate(() => {
        const rgb = (c) => (c.match(/[\d.]+/g) || []).map(Number)
        const lum = ([r, g, b]) => {
            const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
            return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
        }
        const bg = (e) => {
            for (; e; e = e.parentElement) {
                const c = rgb(getComputedStyle(e).backgroundColor)
                if (c.length === 3 || (c.length === 4 && c[3] > 0.5)) return c.slice(0, 3)
            }
            return [255, 255, 255]
        }
        const bad = []
        for (const e of document.querySelectorAll('th, h2, h3, .sknote, .sknote *, #tracknote')) {
            if (!e.getClientRects().length || !e.textContent.trim() || e.closest('.sk')) continue
            const a = lum(rgb(getComputedStyle(e).color)),
                b = lum(bg(e))
            const r = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
            if (r < 4.5)
                bad.push(
                    `${e.tagName.toLowerCase()} "${e.textContent.trim().slice(0, 30)}" ${r.toFixed(2)}:1`,
                )
        }
        return bad
    })

async function open(browser, url, [, w, h], theme, delay, after) {
    const ctx = await browser.newContext({
        viewport: { width: w, height: h },
        colorScheme: theme,
        reducedMotion: 'reduce',
    })
    const page = await ctx.newPage()
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    let release = () => {}
    if (delay) {
        // the page's own answer held back, to see its first paint
        const held = new Promise((r) => (release = r))
        await page.route(delay, async (route) => {
            await held
            await route.continue()
        })
        // after lands only once the held answer has, as on a loaded machine
        if (after)
            await page.route(after, async (route) => {
                await held
                await new Promise((r) => setTimeout(r, 300))
                await route.continue()
            })
    }
    await page.goto(url)
    return { ctx, page, errors, release }
}

async function home(browser, url, home, kind, size, theme) {
    const api = await (await fetch(url + 'api/v1/projects')).json()
    const where = `home ${kind} ${size[0]} ${theme}`
    const { ctx, page, errors, release } = await open(browser, url, size, theme, '**/api/v1/projects')
    // before the answer: the skeleton, nothing of the example data, no project shell
    await page.waitForSelector('body[data-sk] #home .hwrap')
    // the registry's names come at once, each reading, while the home's own answer reads (v48)
    const reg = await (await fetch(url + 'api/v1/registry')).json()
    if (reg.projects.length) {
        await page.waitForSelector('body[data-sk] #home .lcard')
        const names = await page.$$eval('#home .ptable tbody tr', (trs) =>
            trs.map((r) =>
                [...r.cells]
                    .map((c) => c.textContent.trim())
                    .filter(Boolean)
                    .join(' '),
            ),
        )
        const want = reg.projects.map((p) => `reading… ${p.name}`)
        if (names.join('|') !== want.join('|'))
            fail(where, `the first read names ${JSON.stringify(names)}, not ${JSON.stringify(want)}`)
        // every section says it is reading, in words: no shape guesses at what comes
        const shapes = await page.$$eval('#home .sk', (s) => s.length)
        if (shapes) fail(where, `the first read draws ${shapes} skeleton shapes beside the registry's names`)
        const head = await page.$eval('#projbtn .bt', (e) =>
            [e.querySelector('#projname').textContent, e.querySelector(':scope > span').textContent].join(' / '),
        )
        const n = reg.projects.length
        if (head !== `all projects / skein · ${n} project${n === 1 ? '' : 's'}`)
            fail(where, `the first read's header reads "${head}"`)
    } else await page.waitForSelector('body[data-sk] #home .empty')
    // the boxes the answer fills, held from the first read: the same cards, the note, the
    // sections and the projects table's columns, so nothing moves when it lands
    const held = () =>
        page.evaluate(() =>
            [
                '#home .mstrip',
                ...[...document.querySelectorAll('#home .mtile')].map((_, i) => `#home .mtile:nth-child(${i + 1})`),
                '#home .mnote',
                '#home .hwrap > section:nth-of-type(1)',
                '#home .twrap',
                '#home .empty',
            ].map((s) => {
                const e = document.querySelector(s)
                if (!e) return `${s} none`
                const r = e.getBoundingClientRect()
                const cols = e.querySelector('thead tr')?.children.length
                return `${s} ${[r.x, r.y, r.width].map(Math.round).join(',')}${cols ? ` cols ${cols}` : ''}`
            }),
        )
    const was = await held()
    const before = await text(page)
    honest(where + ' (first paint)', before)
    // the registry says at once whether there are projects; who needs you is Home's
    if (/Nothing needs you/.test(before) || (reg.projects.length && /No projects (yet|on this)/.test(before)))
        fail(where, 'answers before the answer is in')
    if (/\b0 of\b|—/.test(before)) fail(where, 'the first read shows a 0 or a dash')
    for (const c of await contrast(page)) fail(where + ' (skeleton)', 'contrast ' + c)
    // the page scrolls clear of the pinned card: at its end, its foot stands over the card
    if (reg.projects.length) {
        const clear = await page.evaluate(() => {
            const box = document.getElementById('home')
            box.scrollTop = box.scrollHeight
            const foot = document.querySelector('#home .lfoot'),
                card = document.querySelector('#home .lcard')
            return Math.round(card.getBoundingClientRect().top - foot.getBoundingClientRect().bottom)
        })
        if (clear < 0) fail(where, `the reading card covers the page's foot by ${-clear} px`)
        await page.evaluate(() => (document.getElementById('home').scrollTop = 0))
    }
    release()
    await page.waitForFunction(() => !document.body.dataset.sk)
    await page.waitForSelector('#home .hwrap .capacity')
    const now = await held()
    for (const [i, b] of was.entries()) if (b !== now[i]) fail(where, `a box moves when the answer lands: ${b} → ${now[i]}`)
    const t = await text(page)
    honest(where, t)
    // no project: the two commands that make one appear, to copy (v48)
    if (kind === 'empty')
        for (const w of ['No projects on this machine yet', 'skein setup --apply', 'skein init --project'])
            if (!t.includes(w)) fail(where, `the empty registry does not say ${w}`)
    // a command to copy wraps in its box at every width, never cut
    for (const c of await page.$$eval('#home .cmd code', (cs) =>
        cs.filter((c) => c.scrollWidth > c.clientWidth + 1).map((c) => c.textContent),
    ))
        fail(where, `the copy box cuts "${c}"`)
    // no machine.toml is skein's defaults, said calmly with its path, and no cap to fill (v48)
    if (api.machine.config === 'none') await drawn(page, where, '#home .mnote')
    const note = await page.$eval('#home .mnote', (e) => e.textContent).catch(() => null)
    if (api.machine.config === 'none') {
        if (!note || !note.includes('skein takes its defaults') || !note.includes(api.machine.configFile))
            fail(where, `no machine.toml is not said with its path: ${note}`)
        if (/machine\.toml sets no cap/.test(t)) fail(where, 'no machine.toml reads as a missing cap')
        // said once: the plan points up at the note
        if (/No machine\.toml yet/.test(t)) fail(where, 'no machine.toml is said twice')
        // the path is from ~: no home folder's name on screen
        if (api.machine.configFile.startsWith(homedir() + '/'))
            fail(where, `the note names the home folder: ${api.machine.configFile}`)
    } else if (note) fail(where, `a machine.toml that reads draws the defaults note: ${note}`)
    // the dash where the answer had null, with its reason
    const tiles = await page.$$eval('#home .mtile', (ts) =>
        ts.map((x) => ({
            l: x.querySelector('.ml')?.textContent,
            v: x.querySelector('.mv b')?.textContent?.trim(),
            tip: x.querySelector('.mv .ur')?.getAttribute('title') ?? '',
        })),
    )
    const tile = (l) => tiles.find((x) => x.l === l) ?? {}
    // a card whose figure is not served is not drawn at all
    if (api.machine.cpuPct === null && tiles.some((x) => x.l === 'CPU load'))
        fail(where, `a CPU load card for a figure not served: ${tile('CPU load').v}`)
    if (api.machine.usedBytes === null && tiles.some((x) => x.l === 'Memory'))
        fail(where, `a Memory card for a figure not served: ${tile('Memory').v}`)
    if (api.machine.cap !== null && !t.includes(`of ${api.machine.cap}`))
        fail(where, "the cap is not machine.toml's")
    if (/\b24\b machine cap|of 24\b/.test(t)) fail(where, "shows the design's cap of 24")
    // each account's binding limit, named
    for (const a of api.accounts) {
        const want = limitSays(a),
            got = await tileSays(page, a.name)
        if (got !== want)
            fail(
                where,
                `account ${a.name} shows ${JSON.stringify(got)}, not its binding limit ${want}`,
            )
    }
    // a value and its unit never break apart: every bar row's parts on one line each
    const wrapped = await page.$$eval('#home .am > *, #home .mtile .mv, #home .mtile .ml', (es) =>
        es
            .filter((e) => {
                // two lines: a piece of its text wholly below another, not just set lower
                const r = document.createRange()
                r.selectNodeContents(e)
                const rs = [...r.getClientRects()].filter((x) => x.width > 0)
                return rs.some((a) => rs.some((b) => b.top >= a.bottom - 1))
            })
            .map((e) => e.textContent.trim()),
    )
    for (const w of wrapped) fail(where, `${JSON.stringify(w)} wraps onto two lines`)
    // an account's limit is never a need (state.NeedOf): it is told in the accounts alone
    if (api.needsYou.some((x) => x.kind === 'account'))
        fail(where, 'the server serves an account as a need')
    const needRows = await page.$$eval('#home .nlist tbody tr', (trs) =>
        trs.map((r) => r.textContent),
    )
    for (const r of needRows)
        if (/claude:|limit|switch line/.test(r)) fail(where, `a need about an account: ${r}`)
    // the RAM column is not served, so it is not drawn
    const heads = await page.$$eval('#home .ptable th', (ths) => ths.map((x) => x.textContent))
    if (heads.includes('RAM')) fail(where, 'the projects table has a RAM column')
    // the projects table: a null is the dash
    for (const p of api.projects) {
        const row = await page.$$eval(`#home tr.prow[data-proj="${p.name}"] td`, (tds) =>
            tds.map((d) => d.textContent.trim()),
        )
        if (p.working === null && row[5] !== '—')
            fail(where, `${p.name}'s Working shows ${row[5]} for null`)
        if (p.resources === null && row[8] !== '—')
            fail(where, `${p.name}'s CPU shows ${row[8]} for null`)
        if (p.phase === null && row[2] !== '—')
            fail(where, `${p.name}'s phase shows ${row[2]} for null`)
        // a value the answer has is drawn, never the dash
        if (p.working !== null && row[5] !== String(p.working))
            fail(where, `${p.name}'s Working shows ${row[5]}, the answer ${p.working}`)
        if (p.phase !== null && row[2] !== p.phase.name)
            fail(where, `${p.name}'s phase shows ${row[2]}, the answer ${p.phase.name}`)
    }
    if (kind === 'fleet' && !api.projects.some((p) => p.working !== null && p.phase !== null))
        fail(where, 'no project has a working count and a phase: the rows prove nothing')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// A need with no time, as null or as Go's zero time (which the page drew as "1 Jan 00:17"),
// is the dash in the home's Since column.
// what an account's row on the Accounts tile should say: the scoped window the answer says binds,
// read, as "97% · Opus week" (#3384), else the higher of the 5 hours and the week, ties to the 5 h
function limitSays(a) {
    const sc = a.binds ? (a.scoped ?? []).find((x) => x.name === a.binds) : null
    if (sc && sc.pct != null) return `${Math.round(sc.pct)}% · ${sc.name} week`
    const s = a.sessionPct,
        w = a.weekPct
    return s == null && w == null ? '—' : w != null && (s == null || w > s) ? `${w}% · week` : `${s}% · 5 h`
}
// what the tile's row for the account called name says
const tileSays = (page, name) =>
    page.$$eval(
        '#home .am',
        (ams, n) =>
            ams
                .find((x) => x.querySelector('span')?.textContent === n)
                ?.querySelector('b')
                ?.textContent?.trim(),
        name,
    )

// an account's scoped window, named (#3384): where the answer says which scoped window binds, its
// row reads "<pct>% · <name> week", and every other row keeps its 5 h or week. No server says
// (binds is #3386's), so the answer is given binds here, over the scoped windows the switcher's
// file holds; without it, the same page names no scoped window at all.
async function scopedNamed(browser, m, size, theme) {
    for (const given of [true, false]) {
        const where = `an account's scoped window, named${given ? '' : ', binds not served'} ${size[0]} ${theme}`
        const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
        let api = null
        await edit(page, '**/api/v1/projects', (h) => {
            for (const a of h.accounts ?? []) {
                const w = (a.scoped ?? []).find((x) => x.pct != null)
                if (given && w && w.pct > Math.max(a.sessionPct ?? 0, a.weekPct ?? 0)) a.binds = w.name
            }
            api = h
        })
        await page.goto(m.url)
        await until(page, () => !document.body.dataset.sk && document.querySelectorAll('#home .am b').length > 0)
        if (!api) fail(where, 'the home answer never came')
        else {
            if (!api.accounts.some((a) => a.scoped?.length))
                fail(where, 'the server serves no scoped window from the switcher\'s file')
            if (given && !api.accounts.some((a) => a.binds)) fail(where, 'no account was given a window that binds')
            for (const a of api.accounts) {
                const want = limitSays(a),
                    got = await tileSays(page, a.name)
                if (got !== want) fail(where, `account ${a.name} shows ${JSON.stringify(got)}, not ${want}`)
            }
        }
        if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
        await ctx.close()
    }
}

async function untimed(browser, url, size, theme) {
    const where = `home untimed ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    await edit(page, '**/api/v1/projects', (h) => {
        h.needsYou = [
            {
                project: 'acme',
                agent: 'hub',
                kind: 'stopped',
                since: null,
                what: 'stopped unexpectedly',
                headline: '',
                title: '',
            },
            {
                project: 'acme',
                agent: 'builder-2',
                kind: 'stopped',
                since: '0001-01-01T00:00:00Z',
                what: 'stopped unexpectedly',
                headline: '',
                title: '',
            },
        ]
    })
    await page.goto(url)
    // the drawn needs, not the skeleton's rows
    await page.waitForFunction(
        () =>
            !document.body.dataset.sk &&
            [...document.querySelectorAll('#home .nlist tbody tr')].some((r) =>
                r.cells[1]?.textContent.trim(),
            ),
    )
    const since = await page.$$eval('#home .nlist tbody tr', (trs) =>
        trs.map((r) => [r.cells[1].textContent.trim(), r.cells[3].textContent.trim()]),
    )
    for (const [who, s] of since)
        if (s !== '—') fail(where, `${who}'s need with no time says ${JSON.stringify(s)}`)
    if (since.length !== 2) fail(where, `${since.length} needs drawn, not 2`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// A need with a long name and a long question stays inside the screen: its What wraps within
// the needs box, which never scrolls sideways, and the page never does either.
async function inside(browser, url, size, theme) {
    const where = `home needs inside ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    await edit(page, '**/api/v1/projects', (h) => {
        h.needsYou = [
            {
                project: 'acme',
                agent: 'builder-2',
                kind: 'waiting',
                since: '2026-10-21T09:12:00Z',
                what: 'Should the release notes name every fix in the register, or only the ones a person would notice, and in which order?',
                headline: 'is waiting on you',
                title: 'Release Notes Builder',
            },
            // three lines' worth of name at a phone, and no time
            {
                project: 'tidy',
                agent: 'reviewer',
                kind: 'waiting',
                since: null,
                what: 'May I merge?',
                headline: 'is waiting on you',
                title: 'Integration Test Runner With A Very Long Name That Keeps On Going Past Two Lines',
            },
        ]
    })
    await page.goto(url)
    await page.waitForFunction(
        () =>
            !document.body.dataset.sk &&
            [...document.querySelectorAll('#home .nlist tbody tr')].some((r) =>
                r.cells[1]?.textContent.trim(),
            ),
    )
    const m = await page.evaluate(() => {
        const box = document.querySelector('#home .nlist').closest('.twrap')
        const edge = Math.min(innerWidth, box.getBoundingClientRect().right)
        const what = document.querySelector('#home .nlist .nwhat')
        return {
            page: document.documentElement.scrollWidth - innerWidth,
            box: box.scrollWidth - box.clientWidth,
            past: [...document.querySelectorAll('#home .nlist tbody td')]
                .filter((td) => td.getBoundingClientRect().right > edge + 0.5)
                .map((td) => td.textContent.trim().slice(0, 30)),
            cut: what.scrollWidth - what.clientWidth,
            who: (() => {
                const w = document.querySelector('#home .nlist .who')
                return Math.max(w.scrollHeight - w.clientHeight, w.scrollWidth - w.clientWidth)
            })(),
            since: getComputedStyle(document.querySelector('#home .nlist td.num'), '::before')
                .content,
            // the long who's box, in lines of its own text: a clamp ends at the second
            lines: (() => {
                const w = document.querySelectorAll('#home .nlist .who')[1]
                // one line: the same box with one letter in it
                const one = w.cloneNode()
                one.textContent = 'X'
                w.after(one)
                const h = one.getBoundingClientRect().height
                one.remove()
                return w.getBoundingClientRect().height / h
            })(),
            dash: getComputedStyle(document.querySelectorAll('#home .nlist td.num')[1]).visibility,
        }
    })
    if (m.page > 0) fail(where, `the page scrolls sideways by ${m.page}px`)
    if (m.box > 0) fail(where, `the needs box scrolls sideways by ${m.box}px`)
    for (const p of m.past) fail(where, `${JSON.stringify(p)} runs past the edge`)
    if (m.cut > 0) fail(where, `the What is cut by ${m.cut}px, not wrapped`)
    // who needs you is the point of the row: never cut short of two lines
    if (m.who > 1) fail(where, `the who is cut by ${m.who}px`)
    // the phone hides the Since header, so the time says what it is
    if (size[1] < 700 && m.since !== '"since "')
        fail(where, `the time stands alone, its ::before is ${m.since}`)
    if (m.lines > 2.05) fail(where, `the clamped who shows ${m.lines.toFixed(2)} lines, past two`)
    // a need with no time: no lone dash where "since" goes on a phone
    if (size[1] < 700 && m.dash !== 'hidden') fail(where, 'a need with no time shows a bare dash')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// Each project's row opens its page: a tab stop, by Enter, and by a click anywhere on the row.
async function rows(browser, url, size, theme) {
    const where = `home rows ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, url, size, theme)
    const row = '#home tr.prow[data-proj="acme"]'
    await page.waitForSelector(row)
    if ((await page.$eval(row, (r) => r.tabIndex)) !== 0) fail(where, 'the row is not a tab stop')
    if ((await page.$eval(row, (r) => getComputedStyle(r).cursor)) !== 'pointer')
        fail(where, 'the row has no pointer cursor')
    await page.focus(row)
    await Promise.all([
        page.waitForURL('**/p/acme/', { timeout: 5000 }).catch(() => {}),
        page.keyboard.press('Enter'),
    ])
    if (!new URL(page.url()).pathname.endsWith('/p/acme/'))
        fail(where, `Enter on the row opened ${page.url()}`)
    await page.goto(url)
    await page.waitForSelector(row)
    // the Phase cell: no link in it, so the row's own click
    await Promise.all([
        page.waitForURL('**/p/acme/', { timeout: 5000 }).catch(() => {}),
        page.click(`${row} td:nth-child(3)`),
    ])
    if (!new URL(page.url()).pathname.endsWith('/p/acme/'))
        fail(where, `a click on the row opened ${page.url()}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// the regions that keep their boxes when the page's answer lands
const STILL = ['#top', '#content', '#scrub', '#panel', '#track', '#ihead']
const boxes = (page) =>
    page.evaluate((sel) => {
        const out = {}
        for (const s of sel) {
            const e = document.querySelector(s)
            if (!e || !e.getClientRects().length) continue
            const r = e.getBoundingClientRect()
            out[s] = [r.x, r.y, r.width, r.height].map(Math.round).join(',')
        }
        return out
    }, STILL)

async function project(browser, url, size, theme) {
    const home = await (await fetch(url + 'api/v1/projects')).json()
    const over = home.accounts.filter(
        (a) => Math.max(a.sessionPct ?? 0, a.weekPct ?? 0) >= home.switchPct,
    )
    const where = `project acme ${size[0]} ${theme}`
    const { ctx, page, errors, release } = await open(
        browser,
        url + 'p/acme/',
        size,
        theme,
        '**/api/v1/p/acme/snapshot',
        '**/api/v1/projects',
    )
    await page.waitForSelector('body[data-sk] #world .skzone', {
        state: 'attached',
    })
    honest(where + ' (first paint)', await text(page))
    for (const c of await contrast(page)) fail(where + ' (skeleton)', 'contrast ' + c)
    await page.evaluate(() => document.fonts.ready)
    const before = await boxes(page)
    release()
    await page.waitForFunction(() => !document.body.dataset.sk && window.__skein)
    await page.waitForSelector('#ihead .ititle')
    const after = await boxes(page)
    for (const k of STILL)
        if (before[k] !== after[k])
            fail(where, `${k} moved when the answer landed: ${before[k]} to ${after[k]}`)
    const t = await text(page)
    honest(where, t)
    // a route not served is said nowhere, and never passes for an error: wire what is
    // served, reserve room for the rest, never draw a placeholder
    const note = await page.$eval('#tracknote', (n) => (n.hidden ? '' : n.textContent))
    if (note) fail(where, `the track without a timeline says ${JSON.stringify(note)}`)
    if (/G-121/.test(t)) fail(where, 'the page says a route is not served')
    // an empty section is not drawn, and v12 has no context-share line
    if (/No messages in this window|No messages to or from|80% context|Close to compaction/.test(t))
        fail(where, 'the page draws an empty section or the dropped context line')
    if (/Resources are unread/.test(t)) fail(where, 'resources are said unread before a read')
    if (await page.$('.sknote.bad')) fail(where, 'a route not served is shown as an error')
    for (const c of await contrast(page)) fail(where, 'contrast ' + c)
    // an account over the line is no need and no chip: the Accounts button's dot shows only
    // while a limit holds an agent's work back, and no agent here is held
    if (over.length) {
        await page.waitForTimeout(500)
        if (!(await page.$eval('#acctwarn', (w) => w.hidden)))
            fail(where, 'the Accounts dot shows with no agent held by a limit')
        if (
            /account over|switch line/.test(
                await drawn(page, where, '#panel'),
            )
        )
            fail(where, 'the overview counts an account as a need')
    }
    // the board's labels are measured unhinted, so a label is as wide on Linux as on a Mac
    const tr = await page.$$eval('#canvas text', (ns) => [
        ...new Set(ns.map((n) => getComputedStyle(n).textRendering)),
    ])
    if (!tr.length || tr.some((v) => v !== 'geometricprecision'))
        fail(where, `the board's text renders ${JSON.stringify(tr)}, not geometricPrecision`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// The second project of the machine, on the same server as acme: tidy has no [teams], so every
// agent reports to the operator. Its page draws its agents from its own answers, every one of
// them in the graph at a place, with no page error (a project with no box once threw on its
// first layout and drew nothing).
async function second(browser, url, size, theme) {
    const where = `project tidy ${size[0]} ${theme}`
    const want = (await (await fetch(url + 'api/v1/p/tidy/snapshot')).json()).agents.map((a) => a.name)
    if (!want.length) fail(where, 'the tidy fixture declares no agent')
    const { ctx, page, errors } = await open(browser, url + 'p/tidy/', size, theme)
    const asked = []
    page.on('request', (r) => {
        const u = new URL(r.url())
        if (u.pathname.startsWith('/api/v1/p/')) asked.push(u.pathname)
    })
    await page.reload()
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    for (const p of asked)
        if (!p.startsWith('/api/v1/p/tidy/')) fail(where, `asked another project's route ${p}`)
    const t = await text(page)
    honest(where, t)
    if (!/\btidy\b/.test(t)) fail(where, 'does not name tidy')
    const nodes = await page.$$eval('#world [data-id]', (gs) =>
        gs.map((g) => ({
            id: g.getAttribute('data-id'),
            tf: g.getAttribute('transform') ?? '',
        })),
    )
    for (const n of want) {
        const g = nodes.find((d) => d.id === n)
        if (!g) fail(where, `${n} is not in the graph`)
        else if (/NaN|undefined/.test(g.tf)) fail(where, `${n} is drawn at ${g.tf}`)
    }
    const bad = await page.$$eval(
        '#world path',
        (ps) => ps.filter((p) => /NaN|undefined/.test(p.getAttribute('d') ?? '')).length,
    )
    if (bad) fail(where, `${bad} lines with no place`)
    // the box of agents with no team says so, and who they report to: here the operator
    await drawn(page, where, '#world text.zlbl[data-team="direct"]', (t) => t.textContent)
    const box = await page
        .$eval('#world text.zlbl[data-team="direct"]', (t) => t.textContent)
        .catch(() => null)
    if (box !== 'no team · reports to you' && box !== 'no team')
        fail(where, `the box with no team is titled ${JSON.stringify(box)}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// The box of agents with no team is titled with the name of the one they report to, from the
// answer: tidy's builder made to report to reviewer, the agent drawn as the hub.
async function noTeam(browser, url, size, theme) {
    const where = `project no team ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    await edit(page, '**/api/v1/p/tidy/snapshot', (s) => {
        for (const a of s.agents) if (a.name === 'builder') a.reportsTo = 'reviewer'
    })
    await page.goto(url + 'p/tidy/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    const want = 'no team · reports to reviewer'
    await drawn(page, where, '#world text.zlbl[data-team="direct"]', (t) => t.textContent)
    const label = await page
        .$eval('#world text.zlbl[data-team="direct"]', (t) => t.textContent)
        .catch(() => null)
    if (label !== want && label !== 'no team')
        fail(where, `the box is titled ${JSON.stringify(label)}`)
    if (/\bdirect\b/i.test(await text(page))) fail(where, 'says direct')
    await page.evaluate(() => window.__skein.select('builder', false))
    await until(page, () => /no team · reports to reviewer/.test(document.querySelector('#panel .meta')?.textContent ?? ''))
    const meta = await drawn(page, where, '#panel .meta', (m) => m.textContent)
    if (!/no team · reports to reviewer/.test(meta))
        fail(where, `the inspector says ${JSON.stringify(meta)}`)
    await page.evaluate(() => window.__skein.openOverview(true))
    // in full where there is room: the box's label, the overview's teams, or the phone's list
    const teams = await page.$$eval('button.team[data-team="direct"] b', (bs) =>
        bs.map((b) => b.textContent),
    )
    await page.evaluate(() => window.__skein.setView('list'))
    await until(page, () => (document.querySelector('#list')?.innerText.trim().length ?? 0) > 0)
    const list = (await drawn(page, where, '#list')).toLowerCase()
    if (label !== want && !teams.includes(want) && !list.includes(want))
        fail(where, `nothing says ${JSON.stringify(want)}`)
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// The sessions outside the roster, one in each state the view serves. Opening one threw
// on its missing log and left the panel where it was; one whose state was unknown offered a start
// line for a session skein never started. The fixture serves no outside session (state is
// read only while the process lives), so the snapshot carries four.
const OUTSIDE = [
    ['tidy · reviewer', 'idle', 'an agent of tidy', '~/repos/tidy', { project: 'tidy', agent: 'reviewer' }],
    ['scratch', 'working', 'a session in no roster', '~/scratch'],
    ['gone', 'unknown', 'a session in no roster', null],
    ["reviewer: tidy's or acme's?", 'unknown', "tidy's or acme's reviewer, not known which", null],
].map(([label, state, description, dir, of]) => ({ label, state, description, dir, session: null, ...of }))
async function outside(browser, url, size, theme) {
    const where = `project outside ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        s.outside = OUTSIDE
    })
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    await openEach(page, where, OUTSIDE, 'opened')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// opens each outside panel in turn and judges it by panelSays
async function openEach(page, where, wants, when) {
    for (const want of wants) {
        const at = `${where} ${when} ${JSON.stringify(want.label)}`
        await page
            .evaluate((n) => window.__skein.select(n, false), want.label)
            .catch((e) => fail(at, `opening it throws ${e.message.split('\n')[0]}`))
        await until(page, (n) => document.querySelector('#panel h2')?.textContent === n, want.label)
        await drawn(page, at, '#panel')
        const [p, h] = await page.$eval('#panel', (e) => [e.innerText, e.innerHTML])
        for (const b of panelSays(p, h, want)) fail(at, b)
    }
}

// The same four as the made-up machine serves them (outside.mjs): its snapshot carries
// each with its state and folder, and the page opens each with no start line and no error.
async function servedOutside(browser, url, size, theme) {
    const where = `project outside served ${size[0]} ${theme}`
    const snap = await (await fetch(url + 'api/v1/p/acme/snapshot')).json()
    for (const want of SERVED) {
        const o = (snap.outside || []).find((x) => x.label === want.label)
        if (!o) fail(where, `the machine serves no ${JSON.stringify(want.label)}`)
        else if (o.state !== want.state || o.dir !== want.dir)
            fail(where, `${JSON.stringify(want.label)} is served ${o.state} in ${o.dir}, not ${want.state} in ${want.dir}`)
    }
    const { ctx, page, errors } = await open(browser, url + 'p/acme/', size, theme)
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, { timeout: 10000 })
        .catch(() => fail(where, 'the page never finished loading'))
    // with /activity not served, the page holds the messages of the answers it has read:
    // before any is read, each panel says whom it talked with is not read yet
    await openEach(page, where, SERVED.map((o) => ({ ...o, talked: undefined, unread: true })), 'cold')
    // hub's answer, which heard from all four, is read when hub is opened
    await page.evaluate(() => window.__skein.select('hub', false))
    await until(page, () => /Talked with/i.test(document.querySelector('#panel')?.innerText ?? ''))
    await openEach(page, where, SERVED, 'warm')
    await listSays(page, where, SERVED)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// The List's row or card for each outside session says its served state beside the outside icon,
// never "outside" for every state, and its name carries no second "outside" tag (#318).
async function listSays(page, where, wants) {
    await page.evaluate(() => window.__skein.setView('list'))
    // the table's rows on a PC, the cards on a phone
    const sel = '#list tr[data-sel], #list button.arow[data-sel]'
    await until(page, (s) => document.querySelectorAll(s).length > 0, sel)
    const rows = await page.$$eval(sel, (els) =>
        els.map((e) => ({
            id: e.dataset.sel,
            state: e.querySelector('td.c-state b, .as b')?.textContent ?? '',
            agent: e.querySelector('td.c-agent, .an')?.innerText ?? '',
        })),
    )
    for (const want of wants) {
        const r = rows.find((x) => x.id === want.label)
        const at = `${where} list ${JSON.stringify(want.label)}`
        if (!r) fail(at, 'it has no row')
        else {
            if (r.state !== want.state) fail(at, `its state reads ${JSON.stringify(r.state)}, not ${want.state}`)
            if (/\boutside\b/i.test(r.agent)) fail(at, `its name carries an outside tag: ${JSON.stringify(r.agent)}`)
        }
    }
}

// An agent a limit holds back: queued, it says until when, and the Accounts button carries the
// one mark of it, a dot with no figure. Needs you does not list it. The button opens the accounts
// in the side panel's place, and Close returns to the overview; the home keeps its popover.
async function accounts(browser, url, size, theme) {
    const where = `accounts ${size[0]} ${theme}`
    const home = await (await fetch(url + 'api/v1/projects')).json()
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    const why = 'queued until 14:40 today (5-hour window resets): claude:work is at 100% of its 5-hour limit'
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        for (const a of s.agents)
            if (a.name === 'builder-2')
                Object.assign(a, { state: 'queued', why, heldByLimit: true })
        s.needsYou = (s.needsYou || []).filter((n) => n.agent !== 'builder-2')
    })
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    await page
        .waitForFunction(() => !document.getElementById('acctwarn').hidden, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'no dot on Accounts while a limit holds builder-2'))
    const dot = await page.$eval('#acctwarn', (w) => ({
        t: w.textContent,
        w: w.getBoundingClientRect().width,
    }))
    if (dot.t !== '' || dot.w > 12)
        fail(where, `the mark is more than a dot: ${JSON.stringify(dot)}`)
    if (!/builder-2|Builder/i.test(await page.$eval('#acctbtn', (b) => b.title)))
        fail(where, 'the dot does not say whose work a limit holds')
    await page.evaluate(() => window.__skein.openOverview(true))
    await until(page, () => window.__skein.state.mode === 'overview' && document.querySelector('#panel')?.innerText.trim())
    const needs = await drawn(page, where, '#panel')
    if (/builder-2[^\n]*(waiting|limit)|claude:work at/i.test(needs))
        fail(where, 'the overview lists the limit as a need')
    // the agent says what holds it
    await page.evaluate(() => window.__skein.select('builder-2', false))
    await until(page, () => document.querySelector('#panel')?.innerText.includes('14:40'))
    if (!(await page.$eval('#panel', (p) => p.innerText)).includes('14:40'))
        fail(where, 'builder-2 does not say it waits until 14:40')
    // Accounts in the panel's place
    await page.click('#acctbtn')
    await until(page, (n) => window.__skein.state.mode === 'accounts' && document.querySelectorAll('#ibody .ac').length >= n, home.accounts.length)
    const st = await page.evaluate(() => window.__skein.state)
    const h2 = await drawn(page, where, '#ihead h2', (h) => h.textContent)
    const cards = await page.$$eval('#ibody .ac', (cs) => cs.length)
    if (st.mode !== 'accounts' || h2 !== 'Accounts' || !st.panelOpen)
        fail(where, `Accounts did not open in the panel: ${st.mode} ${JSON.stringify(h2)}`)
    if (cards !== home.accounts.length)
        fail(where, `${cards} account cards, not ${home.accounts.length}`)
    if (!(await page.$eval('#pop-acct', (p) => p.hidden)))
        fail(where, 'a floating popover opened as well')
    await page.click('#ihead [aria-label="Close the accounts"]')
    await until(page, () => window.__skein.state.mode === 'overview')
    const after = await page.evaluate(() => window.__skein.state)
    if (after.mode !== 'overview' || !after.panelOpen)
        fail(
            where,
            `Close went to ${after.mode}, panel ${after.panelOpen ? 'open' : 'closed'}, not the overview`,
        )
    // the home has no panel: the popover
    await page.goto(url)
    await page.waitForFunction(() => !document.body.dataset.sk && window.__skein)
    await page.click('#acctbtn')
    if (await page.$eval('#pop-acct', (p) => p.hidden))
        fail(where, 'the home does not open the accounts')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// An agent's heartbeat is its transcript's own beats, and the dash with its reason where none was
// read, never a line of zeros; what it does now is the call in flight while it works, else
// "last: <tool> <n> min ago" with no duration.
async function activity(browser, url, size, theme) {
    const where = `activity ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    let unread = false
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        // the fixture's records are hours old on the real clock: the hub is made busy with a
        // call in flight, and the lead keeps the last call the transcript served
        for (const a of s.agents)
            if (a.name === 'hub') {
                a.state = 'working'
                a.doing = {
                    ...a.last,
                    since: new Date(Date.now() - 3 * 60000).toISOString(),
                }
                a.last = null
                if (unread) a.turns = null
            } else if (a.name === 'shop-lead') a.state = 'idle'
    })
    const panel = async (agent) => {
        await page.evaluate((n) => window.__skein.select(n, false), agent)
        await until(page, (n) => window.__skein.state.selected === n && document.querySelectorAll('#ibody .blk').length > 0, agent)
        return page.$$eval('#ibody .blk', (bs) =>
            bs.map((b) => ({
                h: b.querySelector('h3')?.textContent ?? '',
                t: b.innerText,
                ur: b.querySelector('.ur')?.getAttribute('title') ?? '',
                spark: !!b.querySelector('svg.spark'),
            })),
        )
    }
    const blk = (bs, h) => bs.find((b) => b.h.startsWith(h))
    const load = async () => {
        await page.goto(url + 'p/acme/')
        await page
            .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
                timeout: 10000,
            })
            .catch(() => fail(where, 'the page never finished loading'))
    }
    await load()
    const hub = await panel('hub')
    const hd = blk(hub, 'Doing'),
        hh = blk(hub, 'Heartbeat')
    if (!hd || !/for 3 min/.test(hd.t))
        fail(where, `the working hub's call in flight: ${JSON.stringify(hd?.t ?? hub)}`)
    if (!hh || !hh.spark) fail(where, 'the hub has no heartbeat line')
    const lead = await panel('shop-lead')
    const ld = blk(lead, 'Doing')
    if (!ld || !/(last: Bash|Bash ·) \d+ min ago/.test(ld.t) || /for \d+ min/.test(ld.t))
        fail(where, `the idle lead's last call: ${JSON.stringify(ld?.t)}`)
    unread = true
    await load()
    const gone = blk(await panel('hub'), 'Heartbeat')
    if (!gone || gone.spark || !/^unread: /.test(gone.ur) || !gone.t.includes('—'))
        fail(where, `an unread heartbeat: ${JSON.stringify(gone)}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// The states' words: idle is a session at its prompt and has no z; asleep, closed after an idle
// stand-down, carries it; a person's stop is held by you; and no agent ever reads paused, which
// is only the project's phase.
async function words(browser, url, size, theme) {
    const where = `states ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    const why =
        'stopped with skein stop; skein start shop-lead --apply or up --apply brings it back'
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        const set = {
            hub: ['idle', null],
            'shop-lead': ['held by you', why],
            'builder-2': ['asleep', null],
        }
        for (const a of s.agents)
            if (set[a.name])
                Object.assign(a, {
                    state: set[a.name][0],
                    why: set[a.name][1],
                    doing: null,
                })
    })
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    for (const id of ['hub', 'builder-2'])
        await page
            .waitForSelector(`.bird[data-id="${id}"]`, { state: 'attached', timeout: 15000 })
            .catch(() => fail(where, `${id}'s bird is never drawn`))
    const badge = (id) =>
        page
            .$eval(
                `.bird[data-id="${id}"]`,
                (g) => g.querySelector('.badge text')?.textContent ?? '',
            )
            .catch(() => null)
    if ((await badge('hub')) !== '') fail(where, `the idle hub has a badge: ${await badge('hub')}`)
    if ((await badge('builder-2')) !== 'z')
        fail(where, `the asleep builder-2's badge: ${await badge('builder-2')}`)
    // the phase is the project's, in the top bar: the canvas and the panel are the agents'
    const said = () =>
        page.evaluate(() =>
            [...document.querySelectorAll('#content, #panel')].map((e) => e.innerText).join('\n'),
        )
    await page.evaluate(() => window.__skein.openOverview(true))
    await until(page, () => window.__skein.state.mode === 'overview' && document.querySelector('#panel')?.innerText.trim())
    if (/\bpaused\b/i.test(await said())) fail(where, 'an agent reads paused on the overview')
    await page.evaluate(() => window.__skein.select('shop-lead', false))
    await until(page, () => document.querySelector('#panel')?.innerText.includes('held by you'))
    const panel = await page.$eval('#panel', (p) => p.innerText)
    if (
        !panel.includes('held by you') ||
        !panel.includes('stopped with skein stop') ||
        /\bpaused\b/i.test(panel)
    )
        fail(where, `shop-lead's panel: ${JSON.stringify(panel.slice(0, 200))}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// The calm of v12: a working agent with no task read says
// its last call and never the dash, in the inspector and in List; an agent with no team says
// so; nothing waiting is said once, by the header's pill; no context ring is drawn or
// explained; sideways is the messages' cyan; and turns a minute now is the last whole minute.
async function calm(browser, url, size, theme) {
    const where = `calm ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    const since = new Date(Date.now() - 4 * 60000).toISOString()
    const now = new Date(Date.now() - 20000).toISOString()
    const turns = Array.from({ length: 30 }, (_, i) => (i === 29 ? 0 : 6))
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        for (const a of s.agents) {
            if (a.state === 'waiting') Object.assign(a, { state: 'idle', why: null })
            if (a.name === 'builder-2')
                Object.assign(a, {
                    state: 'working',
                    why: null,
                    doing: null,
                    task: null,
                    turns,
                    last: { tool: 'Monitor', target: null, since, source: 'transcript' },
                })
            if (a.name === 'shop-lead')
                Object.assign(a, {
                    state: 'working',
                    why: null,
                    doing: null,
                    task: null,
                    last: { tool: 'Bash', target: null, since: now, source: 'transcript' },
                })
        }
    })
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    const said = (re) =>
        page.evaluate(
            (src) => (document.body.innerText.match(new RegExp(src, 'gi')) || []).length,
            re,
        )
    await page.evaluate(() => window.__skein.openOverview(true))
    await until(page, () => window.__skein.state.mode === 'overview' && document.querySelector('#panel')?.innerText.trim())
    const once = await said('nothing (needs|is waiting on) you|nothing needed you')
    if (once !== 1) fail(where, `nothing waiting is said ${once} times, not once`)
    const tile = await page
        .$$eval(
            '#panel .stat',
            (ss) =>
                ss.find((x) => /turns a minute/.test(x.innerText))?.querySelector('b')?.textContent,
        )
        .catch(() => null)
    if (tile != null && Number(tile) === 0)
        fail(where, 'turns a minute now reads 0 beside a line that is not')
    if (await page.$('#world .ctx, #world .ctxbg')) fail(where, 'a context ring is drawn')
    const legend = await drawn(page, where, '#helpbody', (b) => b.textContent)
    if (/80% or more|context used/.test(legend)) fail(where, 'the legend explains context rings')
    if (!/sideways/.test(legend)) fail(where, 'the legend has no sideways line')
    const side = await page
        .$eval('#helpbody', (b) =>
            [...b.querySelectorAll('.li')]
                .find((l) => /sideways/.test(l.textContent))
                ?.querySelector('path')
                ?.getAttribute('stroke'),
        )
        .catch(() => null)
    if (side !== 'var(--action)')
        fail(where, `sideways is drawn in ${side}, not the messages' cyan`)
    await page.evaluate(() => window.__skein.select('builder-2', false))
    await until(page, () => /last: Monitor 4 min ago/.test(document.querySelector('#panel')?.innerText ?? ''))
    const panel = await drawn(page, where, '#panel')
    if (!/last: Monitor 4 min ago/.test(panel))
        fail(where, `the inspector's Doing: ${JSON.stringify(panel.slice(0, 300))}`)
    if (/DOING NOW\s*\n\s*—/i.test(panel)) fail(where, 'the inspector says Doing now —')
    if (/team direct/i.test(panel)) fail(where, 'the inspector says team direct')
    await page.evaluate(() => window.__skein.setView('list'))
    await until(page, () => /last: Monitor 4 min ago/.test((document.querySelector('#list:not([hidden]), .tview') || document.body).innerText))
    const list = await page.evaluate(
        () => (document.querySelector('#list:not([hidden]), .tview') || document.body).innerText,
    )
    if (!/last: Monitor 4 min ago/.test(list))
        fail(where, "List's builder-2 does not say its last call")
    if (/working · —/.test(list)) fail(where, 'List says working · —')
    if (!/last: Bash just now/.test(list)) fail(where, 'a call under a minute ago is not just now')
    if (/\b0 min\b/.test(list)) fail(where, 'List says 0 min')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// What the server serves is drawn, with /timeline, /activity and /samples not served: the
// hub's messages, tokens today, worktree and unsaved work, changed settings, its
// processes now, and the project's feed and MCP calls. The answers are the fixture's, moved to
// the real clock and given what the fixture lacks (a branch far ahead, a settings change).
async function served(browser, url, size, theme) {
    const where = `served ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
    await edit(page, '**/api/v1/p/acme/snapshot', (s) => {
        const t = 'transcript'
        s.events = [
            {
                at: ago(2),
                agent: 'hub',
                kind: 'compaction',
                what: 'the context was compacted',
                source: t,
            },
            {
                at: ago(3),
                agent: 'hub',
                kind: 'sideways',
                what: 'hub to builder-2',
                source: t,
            },
            {
                at: ago(4),
                agent: 'shop-lead',
                kind: 'start',
                what: 'a session started',
                source: t,
            },
        ]
        const tool = {
            tool: 'get_pull_request',
            calls: 2,
            errors: 0,
            last: ago(5),
        }
        s.mcp = [{ server: 'github', tools: [tool], calls: 2, errors: 0, last: ago(5) }]
        for (const a of s.agents)
            if (a.name === 'hub') {
                // the fixture's record is hours old on the real clock: the hub is made busy
                a.state = 'working'
                a.git = {
                    path: '~/acme/agents/hub',
                    branch: 'feat-1',
                    dirty: 0,
                    unpushed: 64,
                    source: 'git',
                }
                a.config = {
                    started: 'aaa',
                    now: 'bbb',
                    changed: true,
                    fields: ['deny (restart, resume)'],
                }
                // what runs beside it: one shell on, one done, and a subagent
                a.background = {
                    shells: 1,
                    monitors: 0,
                    workflows: 0,
                    subagents: 1,
                    source: t,
                }
                a.work = [
                    {
                        kind: 'shell',
                        what: 'go test ./...',
                        status: 'launched',
                        start: ago(6),
                        end: null,
                        tokens: null,
                    },
                    {
                        kind: 'shell',
                        what: 'make check',
                        status: 'completed',
                        start: ago(40),
                        end: ago(35),
                        tokens: null,
                    },
                    {
                        kind: 'subagent',
                        what: 'Explore: find the gate',
                        status: 'running',
                        start: ago(2),
                        end: null,
                        tokens: null,
                        type: 'Explore',
                    },
                ]
                a.usage = {
                    memMean: 400 << 20,
                    memP95: null,
                    memPeak: null,
                    cpuMean: 12.5,
                    cpuP95: null,
                    samples: 1,
                    thin: true,
                    source: 'proc',
                }
            }
    })
    // the fixture's messages are older than the page's window on the real clock: read from
    // the day before, to a fixed end under the 30 days one answer may cover, so the window
    // never grows with the clock (it passed 30 days on 19 Nov and the route answered 400)
    const wide = (u) => {
        const x = new URL(u)
        x.searchParams.set('from', '2026-10-20T00:00:00Z')
        x.searchParams.set('to', '2026-11-18T00:00:00Z')
        return x.toString()
    }
    // the hub's own answer waits until the tabs it fills are seen without it
    let answer
    const held = new Promise((r) => (answer = r))
    await page.route('**/api/v1/p/acme/agents/hub?*', async (route) => {
        await held
        const r = await route.fetch({ url: wide(route.request().url()) })
        const d = await r.json()
        d.messages = d.messages.map((m, i) => ({ ...m, at: ago(3 + i) }))
        const p = (pid, name, kind, mb) => ({
            pid,
            name,
            kind,
            bytes: mb << 20,
            rss: mb << 20,
            cpuPct: 1.5,
            children: null,
        })
        d.process = [p(4101, 'claude', 'runtime', 380), p(4188, 'node', 'mcp', 55)]
        await route.fulfill({ response: r, json: d })
    })
    const api = await (await fetch(wide(url + 'api/v1/p/acme/agents/hub?x=1'))).json()
    if (!api.messages.length)
        fail(where, 'the fixture serves the hub no message: this proves nothing')
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, {
            timeout: 10000,
        })
        .catch(() => fail(where, 'the page never finished loading'))
    // the overview: the feed and the project's MCP calls, and no block of dashes for what is
    // not served
    await page.evaluate(() => window.__skein.openOverview(true))
    await until(page, () => /Recent events/i.test(document.querySelector('#panel')?.innerText ?? ''))
    const ov = await page.$eval('#panel', (p) => p.innerText)
    if (!/Recent events/i.test(ov) || /Nothing yet/.test(ov))
        fail(where, `the overview's feed: ${JSON.stringify(ov.slice(0, 400))}`)
    if (/no MCP calls/.test(ov) || !/github \d/.test(ov))
        fail(where, "the overview does not draw the snapshot's MCP calls")
    if (/In this window/i.test(ov))
        fail(where, 'the counts that wait for /timeline and /activity are drawn')
    // nothing needs you is said once, in the header, and not again in the panel
    if (/nothing needs you/i.test(ov))
        fail(where, "the overview says nothing needs you again under the header's pill")
    // the fleet's background is the agents' own, never 0 over the hub's shell
    if (!/1 shell · 0 workflows · 1 subagent running across the fleet/.test(ov))
        fail(
            where,
            `the fleet's background work: ${JSON.stringify(ov.match(/\d+ shells?[^\n]*/)?.[0])}`,
        )
    // the hub, tab by tab
    await page.evaluate(() => window.__skein.select('hub', false))
    const tab = async (k) => {
        await page.evaluate(
            (k) => document.querySelector(`#ibody button[data-tab="${k}"]`)?.click(),
            k,
        )
        await page.waitForTimeout(250)
        return page.$eval('#panel', (p) => p.innerText)
    }
    // before its answer is in, the tabs it fills keep their skeleton: never 0, never not running
    for (const k of ['tokens', 'res', 'messages']) {
        const t = await tab(k)
        const sk = await page.$$eval('#ibody .sk', (x) => x.length)
        if (!sk || /messages received|Not running at this time/.test(t))
            fail(where, `the hub's ${k} tab before its answer: ${JSON.stringify(t.slice(-200))}`)
    }
    answer()
    const bg = await tab('bg')
    if (
        !bg.includes('go test ./...') ||
        bg.includes('make check') ||
        !/Explore\s*·\s*find the gate/.test(bg)
    )
        fail(where, `the hub's background: ${JSON.stringify(bg.slice(-300))}`)
    await page
        .waitForFunction(
            () => /Messages \(\d+\)/.test(document.getElementById('panel').innerText),
            null,
            {
                timeout: 5000,
            },
        )
        .catch(() => {})
    const top = await page.$eval('#panel', (p) => p.innerText)
    if (
        !top.includes('Settings changed since it started') ||
        !top.includes('deny (restart, resume)')
    )
        fail(where, "the hub's changed settings are not said")
    const msgs = await tab('messages')
    // every one whose other end the page knows: an agent, or a session outside the fleet
    const n = +(msgs.match(/Messages \((\d+)\)/)?.[1] ?? 0)
    const convs = await page.$$eval('#ibody .convs li', (ls) => ls.length)
    if (!n || !convs || /No messages to or from/.test(msgs))
        fail(
            where,
            `the hub's ${api.messages.length} messages: ${JSON.stringify(msgs.slice(-300))}`,
        )
    const tok = await tab('tokens')
    if (/—\s*written/.test(tok) || !/written/.test(tok))
        fail(where, `the hub's tokens today: ${JSON.stringify(tok.slice(-300))}`)
    const wh = await tab('where')
    if (
        !wh.includes('feat-1') ||
        !wh.includes('64 commits not pushed') ||
        !/worktree\s+\S*agents\/hub/.test(wh)
    )
        fail(where, `the hub's worktree and unsaved work: ${JSON.stringify(wh.slice(-300))}`)
    const res = await tab('res')
    if (/unread|G-121/.test(res) || !/% *\n*CPU/.test(res) || !res.includes('claude'))
        fail(where, `the hub's processes now: ${JSON.stringify(res.slice(-300))}`)
    if (/CPU, the last/.test(res))
        fail(where, 'a trend over the window is drawn with no samples served')
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// The home's own answer late, then failed once, the way a cold or loaded server answers 503 when
// it takes longer than its budget: the registry's names are drawn first, the error stands in its
// place, and the retry's answer is the home, drawn in full, with no switcher said in words. The
// held answer and the failure are the check's own, not a run's luck, so it fails every time the
// page stops at its error (#4706).
async function recovered(browser, m, size, theme) {
    const where = `home recovered ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    let asked = 0
    await page.route('**/api/v1/projects', async (route) => {
        if (asked++) return route.continue()
        // past the registry's first draw, then the server's own refusal
        await page.waitForFunction(() => /reading/.test(document.querySelector('#home')?.innerText ?? ''), null, { timeout: 15000 }).catch(() => {})
        await route.fulfill({ status: 503, contentType: 'text/plain', body: 'the view took longer than 15s to answer' })
    })
    await page.goto(m.url)
    await until(page, () => /no account switcher/.test(document.querySelector('#home .mtile:last-child')?.innerText ?? ''))
    const tile = await drawn(page, where, '#home .mtile:last-child')
    if (asked < 2) fail(where, `the home was asked ${asked} time(s); the check needs its failure and a retry`)
    if (!tile.includes('no account switcher on this machine'))
        fail(where, `the home stays on its error after the retry's answer: ${JSON.stringify(tile)}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await ctx.close()
}

// The switcher's own states: its usage file cut off is red in the strip, on the
// Accounts button and in the panel, every limit "unread" in words, never a figure and never 0;
// every account past its line is one amber need, and the board says until when a start waits; no
// switcher at all is said calmly on the home, in words, not a bare dash.
async function switcher(browser, m, kind, size, theme) {
    const where = `accounts ${kind} ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, m.url + 'p/acme/', size, theme)
    const loaded = () =>
        page
            .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, { timeout: 15000 })
            .catch(() => fail(where, 'the page never finished loading'))
    if (kind !== 'none') await loaded()
    if (kind === 'unread') {
        await page
            .waitForSelector('#acstrip:not([hidden])', { timeout: 10000 })
            .catch(() => fail(where, 'no strip while cswap cannot be read'))
        const st = await page.evaluate(() => {
            const s = document.getElementById('acstrip'),
                v = document.querySelector('.view:not([hidden])')
            return {
                t: s?.textContent ?? '',
                below: s && v ? Math.round(v.getBoundingClientRect().top - s.getBoundingClientRect().bottom) : null,
                down: document.getElementById('acctbtn').classList.contains('down'),
            }
        })
        if (!st.t.includes("cswap can't be read")) fail(where, `the strip reads ${JSON.stringify(st.t)}`)
        if (st.below == null || st.below < 0) fail(where, `the strip covers the view by ${-st.below} px`)
        if (!st.down) fail(where, 'the Accounts button is not red')
        await page.click('#acctbtn')
        await page.waitForSelector('#ibody .acnote.bad', { timeout: 5000 }).catch(() => fail(where, 'no red card in the panel'))
        const panel = await drawn(page, where, '#ibody')
        if (!panel.includes('its usage file did not read: unexpected end of JSON input'))
            fail(where, "the panel does not say in words why cswap can't be read")
        if (/usage\.json/.test(panel)) fail(where, "the panel names the switcher's file by its path")
        const head = await drawn(page, where, '#ihead .st', (e) => e.textContent)
        if (!/^cswap unread at \S/.test(head)) fail(where, `the panel's header reads ${JSON.stringify(head)}`)
        // the same words for an account as when it reads
        if (!/work\s+active for new starts/.test(panel)) fail(where, 'the active account is not called active for new starts')
        if (!/every start is refused/.test(panel)) fail(where, 'the panel does not say every start is refused')
        const cards = await page.$$eval('#ibody .ac', (cs) => cs.map((c) => c.innerText))
        if (!cards.length) fail(where, 'no account is listed')
        for (const c of cards)
            if ((c.match(/unread/g) || []).length !== 2 || /%|\b0\b|—/.test(c))
                fail(where, `an account does not read unread for each limit: ${JSON.stringify(c)}`)
        await page.goto(m.url)
        await page.waitForFunction(() => !document.body.dataset.sk)
        await until(page, () => /unread/.test(document.querySelector('#home .mtile:last-child')?.innerText ?? ''))
        const tile = await drawn(page, where, '#home .mtile:last-child')
        if (!/unread/.test(tile) || !tile.includes("cswap can't be read") || /%|—/.test(tile))
            fail(where, `the home's Accounts tile reads ${JSON.stringify(tile)}`)
    } else if (kind === 'past') {
        await page
            .waitForFunction(() => /1 needs? you/.test(document.getElementById('sum2').textContent), null, { timeout: 10000 })
            .catch(() => fail(where, 'the header does not count every account past its line as a need'))
        // Recent events say why builder-2 is queued, as its List row does
        await until(page, () => /builder-2 queued · account/.test(document.querySelector('#panel')?.innerText ?? ''))
        const feed = await drawn(page, where, '#panel')
        if (!/builder-2 queued · account, until \d{1,2}:\d\d/.test(feed))
            fail(where, `Recent events say ${JSON.stringify((feed.match(/builder-2 queued.*/) || [''])[0])}`)
        if (/no room yet/.test(feed)) fail(where, 'Recent events say no room yet')
        const off = await page.$$eval('#world .zoff', (z) => z.map((e) => e.textContent).join('|'))
        if (!/queued: account, \d{1,2}:\d\d/.test(off)) fail(where, `the board does not say until when builder-2 waits: ${off}`)
        await page.evaluate(() => window.__skein.openOverview(true))
        await until(page, () => /Every account is past/.test(document.querySelector('#panel')?.innerText ?? ''))
        const ov = await drawn(page, where, '#panel')
        if (!/Every account is past cswap's 85% line/.test(ov)) fail(where, 'Needs you does not hold every account past its line')
        await page.click('#panel [data-accts]').catch(() => fail(where, 'the need does not open the accounts'))
        await page.waitForSelector('#ibody .acnote.attn', { timeout: 5000 }).catch(() => fail(where, 'no amber card in the accounts'))
        const panel = await drawn(page, where, '#ibody')
        if (/agents? moves? to the account/.test(panel)) fail(where, 'a card says an agent moves, with nowhere to move to')
        // who waits, and until when, since the box says it in one line
        if (!panel.includes("builder-2 waits for work's reset.")) fail(where, 'the accounts do not say who waits for which reset')
        // past the line needs you and is not broken: amber, never red
        const red = await page.evaluate(() => ({
            bars: document.querySelectorAll('#ibody .bar.bad').length,
            dot: !document.getElementById('acctwarn').hidden && !document.getElementById('acctwarn').classList.contains('attn'),
        }))
        if (red.bars || red.dot) fail(where, `past the line draws red: ${JSON.stringify(red)}`)
        // one line where no agent runs, never two
        for (const c of await page.$$eval('#ibody .ac', (cs) => cs.map((c) => c.innerText)))
            if (/running here/.test(c)) fail(where, `a card says who runs on it twice: ${JSON.stringify(c)}`)
        const head = await drawn(page, where, '#ihead .st', (e) => e.textContent)
        if (head !== 'cswap switches at 85% · live') fail(where, `the panel's header reads ${JSON.stringify(head)}`)
        if (/cswap can't be read/.test(panel)) fail(where, 'every account past its line reads as cswap unread')
        // the List says it over its rows with the panel open, since Needs you 0 can't count it;
        // the queued say why, and one never started has no For
        await page.evaluate(() => window.__skein.setView('list'))
        await until(page, () => !!document.querySelector('#list .nstrip')?.textContent && /account, until \d{1,2}:\d\d/.test(document.getElementById('list').innerText))
        const list = await page.evaluate(() => {
            const l = document.getElementById('list'),
                cell = [...l.querySelectorAll('tr.trow')].find((r) => /builder-3/.test(r.textContent))
            return {
                strip: (l.querySelector('.nstrip') || {}).textContent || '',
                text: l.innerText,
                since: cell ? cell.querySelector('td.c-since')?.textContent.trim() : null,
            }
        })
        if (!list.strip.includes("Every account is past cswap's 85% line · builder-2 waits for work's reset"))
            fail(where, `the List's strip reads ${JSON.stringify(list.strip)}`)
        if (!/account, until \d{1,2}:\d\d/.test(list.text) || /no room yet/.test(list.text))
            fail(where, 'the List does not say why builder-2 is queued')
        if (size[1] >= 700 && list.since !== '—') fail(where, `builder-3, never started, reads For ${JSON.stringify(list.since)}`)
    } else {
        await page.goto(m.url)
        await page.waitForFunction(() => !document.body.dataset.sk)
        await until(page, () => /no account switcher/.test(document.querySelector('#home .mtile:last-child')?.innerText ?? ''))
        const tile = await drawn(page, where, '#home .mtile:last-child')
        if (!tile.includes('no account switcher on this machine') || /—/.test(tile))
            fail(where, `no switcher is not said in words: ${JSON.stringify(tile)}`)
        // the accounts say so too, and no switcher's setting
        await page.goto(m.url + 'p/acme/')
        await loaded()
        await page.click('#acctbtn')
        await until(page, () => !!document.querySelector('#ihead .st')?.textContent && !!document.getElementById('ibody')?.innerText.trim())
        const head = await drawn(page, where, '#ihead .st', (e) => e.textContent)
        const panel = await drawn(page, where, '#ibody')
        if (head !== 'no account switcher' || !/No account switcher on this machine/.test(panel) || /switch(es|ing) at/.test(head + panel))
            fail(where, `with no switcher the accounts read ${JSON.stringify(head + ' | ' + panel.slice(0, 200))}`)
    }
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

// The List's bar: the state chips by group, a group's states on together, Needs
// you amber until it is picked, "N of M · Clear" while filtered, and By state in its order, what
// needs you first and the not running last: dimmed rows on a desktop, one line of names on a phone.
async function listBar(browser, url, size, theme) {
    const where = `list bar ${size[0]} ${theme}`
    const { ctx, page, errors } = await open(browser, 'about:blank', size, theme)
    // the contract's words: one waits on you, one works, one is queued, the rest are idle
    const states = ['waiting on you', 'working', 'queued', 'idle']
    let queued = ''
    await page.route('**/api/v1/p/acme/snapshot', async (route) => {
        const r = await route.fetch()
        const s = await r.json()
        s.agents.forEach((a, i) => Object.assign(a, { state: states[Math.min(i, 3)] }))
        // the queued one waits on its team's share, since ten minutes ago, as the ledger says it
        Object.assign(s.agents[2], {
            why: "queued: team shop's share 0.5 of cap 4 is 2, and 2 run",
            since: new Date(Date.now() - 10 * 60000).toISOString(),
        })
        queued = s.agents[2].name
        await route.fulfill({ response: r, json: s })
    })
    await page.goto(url + 'p/acme/')
    await page
        .waitForFunction(() => !document.body.dataset.sk && window.__skein, null, { timeout: 10000 })
        .catch(() => fail(where, 'the page never finished loading'))
    await page.evaluate(() => window.__skein.setView('list'))
    await until(page, (n) => [...document.querySelectorAll('#list tr.trow, #list .arow')].some((r) => r.textContent.includes(n) && /share/.test(r.textContent)), queued)
    // the queued say why in few words, and a desktop's For is since the hold began
    const q = await page.evaluate((n) => {
        const l = document.getElementById('list'),
            row = [...l.querySelectorAll('tr.trow, .arow')].find((r) => r.textContent.includes(n))
        return { text: l.innerText, row: row ? row.innerText : '', since: row?.querySelector('td.c-since')?.textContent.trim() ?? null }
    }, queued)
    if (!q.row.includes("shop's share, 2 of 2") || /no room yet/.test(q.text))
        fail(where, `the queued ${queued} reads ${JSON.stringify(q.row)}`)
    if (size[1] >= 700 && q.since !== '10 min') fail(where, `the queued ${queued} reads For ${JSON.stringify(q.since)}, not 10 min`)
    const bar = () =>
        page.evaluate(() => {
            const l = document.getElementById('list')
            return {
                chips: [...l.querySelectorAll('.chips .chip2')].map((c) => ({
                    t: c.textContent.trim(),
                    f: c.dataset.filter,
                    on: c.getAttribute('aria-pressed'),
                    need: c.classList.contains('need'),
                })),
                sum: (l.querySelector('.tsum, .lsum > span:last-child') || {}).textContent || '',
                groups: [...l.querySelectorAll('.grow b, .ghead .gt')].map((g) => g.textContent.replace(/\s+/g, ' ').trim()),
                off: [...l.querySelectorAll('tr.offrow')].length,
                names: (l.querySelector('.offnames') || {}).textContent || '',
                rows: [...l.querySelectorAll('.arow[data-sel], tr.trow[data-sel]')].map((r) => r.dataset.sel),
            }
        })
    const all = await bar()
    // each agent once, the hub under the hub whatever its team
    const twice = all.rows.filter((id, i) => all.rows.indexOf(id) !== i)
    if (twice.length) fail(where, `By team lists ${JSON.stringify(twice)} twice`)
    // one count of the fleet on every size: "N of M running", then "Working · n of M · Clear"
    const of = +(/^(\d+) of (\d+) running$/.exec(all.sum.trim()) || [])[2]
    const want = ['Needs you', 'Working', 'Standing down', 'Idle', 'Not running']
    if (all.chips.slice(0, 5).map((c) => c.t.replace(/ \d+.*$/, '')).join('|') !== want.join('|'))
        fail(where, `the chips read ${JSON.stringify(all.chips.map((c) => c.t))}`)
    const need = all.chips[0] || {}
    if (need.f !== 'waiting,crashed' || !need.need) fail(where, `Needs you is ${JSON.stringify(need)}, not amber over waiting and crashed`)
    if (/Clear/.test(all.sum) || !/running/.test(all.sum))
        fail(where, `unfiltered, the count reads ${JSON.stringify(all.sum)}`)
    await page.click('#list .chip2[data-filter^="working"]')
    await until(page, () => document.querySelector('#list .chip2[data-filter^="working"]')?.getAttribute('aria-pressed') === 'true')
    const f = await bar()
    const work = f.chips.find((c) => c.f.startsWith('working')) || {}
    if (work.on !== 'true' || !/ ×$/.test(work.t)) fail(where, `the picked chip reads ${JSON.stringify(work)}`)
    const n = +(/(\d+) of/.exec(f.sum) || [])[1]
    if (!/\d+ of \d+ · Clear/.test(f.sum) || n !== +(/Working (\d+)/.exec(work.t) || [])[1])
        fail(where, `filtered by Working, the count reads ${JSON.stringify(f.sum)}`)
    if (!of || !f.sum.trim().startsWith(`Working · ${n} of ${of} · `))
        fail(where, `unfiltered ${JSON.stringify(all.sum)}, filtered ${JSON.stringify(f.sum)}: not one count`)
    await page.click('#list [data-tclear]')
    await page.click('#list [data-tgroup="state"]')
    await until(page, () => document.querySelector('#list [data-tgroup="state"]')?.getAttribute('aria-pressed') === 'true' && !!document.querySelector('#list .grow b, #list .ghead .gt'))
    const g = await bar()
    const order = g.groups.map((x) => x.replace(/[ ·]*\d+.*$/, '').toLowerCase())
    const at = (w) => order.indexOf(w)
    if (at('needs you') !== 0 || !(at('working') < at('idle') && at('idle') < at('not running')))
        fail(where, `By state's groups are ${JSON.stringify(g.groups)}`)
    if (size[1] >= 700 ? !g.off : !/\(queued\)/.test(g.names))
        fail(where, size[1] >= 700 ? 'By state does not dim the not running' : `the not running read ${JSON.stringify(g.names)}`)
    if (errors.length) fail(where, 'page errors: ' + errors.join('; '))
    await ctx.close()
}

/** The tasks, each one page: the home over both machines and the project, every size and theme. */
export function tasks(fleet, empty, cswap = {}, outsiders) {
    const out = []
    for (const size of SIZES)
        for (const theme of THEMES) {
            out.push((b) => home(b, fleet.url, fleet.home, 'fleet', size, theme))
            out.push((b) => home(b, empty.url, empty.home, 'empty', size, theme))
            out.push((b) => project(b, fleet.url, size, theme))
            out.push((b) => second(b, fleet.url, size, theme))
            out.push((b) => untimed(b, fleet.url, size, theme))
            out.push((b) => inside(b, fleet.url, size, theme))
            out.push((b) => rows(b, fleet.url, size, theme))
            out.push((b) => noTeam(b, fleet.url, size, theme))
            out.push((b) => calm(b, fleet.url, size, theme))
            out.push((b) => listBar(b, fleet.url, size, theme))
            out.push((b) => outside(b, fleet.url, size, theme))
            if (outsiders) out.push((b) => servedOutside(b, outsiders.url, size, theme))
        }
    // the accounts at a phone, a tablet and a PC
    for (const size of [...SIZES, ['tablet', 820, 1180]]) {
        out.push((b) => accounts(b, fleet.url, size, 'light'))
        out.push((b) => activity(b, fleet.url, size, 'light'))
        out.push((b) => words(b, fleet.url, size, 'light'))
        out.push((b) => served(b, fleet.url, size, 'light'))
    }
    for (const [kind, m] of Object.entries(cswap))
        for (const size of SIZES) for (const theme of THEMES) out.push((b) => switcher(b, m, kind, size, theme))
    if (cswap.none) for (const size of SIZES) for (const theme of THEMES) out.push((b) => recovered(b, cswap.none, size, theme))
    if (cswap.past) for (const size of SIZES) for (const theme of THEMES) out.push((b) => scopedNamed(b, cswap.past, size, theme))
    return out
}
