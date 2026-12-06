// make page-tests, make check's page half: the binary's page in ONE headless Chromium, no
// photograph and no reference drawn. Two things are held, side by side on as many workers as
// the machine's memory allows (lib/workers.mjs):
//
// - Reading a machine (real.mjs): the dash for null, no example data, the empty registry, the
//   binding limits, the skeleton first and the boxes still when the answer lands, and the
//   switcher unread, every account past its line, and none at all (v48).
// - The design's own rules as DOM assertions: the approved checker (harness.html), every one
//   of its steps on the example data at a phone and a PC, light and dark, the project and the
//   home, and the project at parity's widest, 2560, light: 8 px between boxes, nothing over
//   its box or the screen, 44 px taps, type sizes and contrast from computed styles. make parity (photographs against the reference) proved the
//   page equal to the design; this keeps its rules on every push.
// - What the page asks the network for (network.mjs): in real mode its assets and the view's
//   contract alone, and in demo mode nothing under /api (#2154).
// - Fit's floors: the example fleet whole on screen at about 100% at 1512 and 37% on a phone.
//
//   node page/run.mjs [--port 7496]   (default: two free ports)

import { chromium } from '@playwright/test'
import pixelmatch from 'pixelmatch'
import { PNG } from 'pngjs'
import { machine } from './machine.mjs'
import { network, networkControl } from './network.mjs'
import { SIZES, THEMES, findings, tasks } from './real.mjs'
import { T0, harness, pause, seeded } from '../lib/harness.mjs'
import { pool, workers } from '../lib/workers.mjs'
import { found, judge, scan, verdict } from '../lib/axe.mjs'

const arg = (k, d) => {
    const i = process.argv.indexOf('--' + k)
    return i > 0 ? process.argv[i + 1] : d
}
const PORT = +arg('port', 0)
const t0 = Date.now()

// the checker's own case: rule 4 takes a line ending at a lead on its box's top edge as a
// connector, and still fails one that runs through the box's inside to reach that lead
async function throughToLead() {
    const S = window.__skein,
        d = document
    S.setView('graph')
    d.getElementById('zfit').click()
    await window.__advance(800)
    const num = (e, k) => +e.getAttribute(k)
    const zones = [...d.querySelectorAll('#world rect.zone')].map((r) => ({
        x: num(r, 'x'),
        y: num(r, 'y'),
        w: num(r, 'width'),
        h: num(r, 'height'),
    }))
    let line = null
    for (const g of d.querySelectorAll('#world .bird')) {
        const m = /translate\(([-\d.]+) ([-\d.]+)\)/.exec(g.getAttribute('transform') || '')
        const z = m && zones.find((z) => Math.abs(+m[2] - z.y) <= 1 && +m[1] > z.x && +m[1] < z.x + z.w)
        if (z) {
            line = [
                [+m[1], z.y + z.h + 40],
                [+m[1], +m[2] - 30],
            ]
            break
        }
    }
    if (!line) return 'the checker case found no lead on a box edge'
    const routes = S.routes
    S.routes = () => ({ ...routes(), through: line })
    try {
        const can = window.chk().can || []
        return can.includes('line crosses a team box')
            ? ''
            : `the checker passes a line through a box to its lead: ${JSON.stringify(can)}`
    } finally {
        S.routes = routes
    }
}

// waits in real time for the page to draw, FRAME ms at the least, and then, up to most ms in
// all, until no CSS transition runs in p: drawing, a resize observer and the transitions run on
// the real clock, not the frozen one, and the checks read what they leave
const FRAME = 40
const moving = () => document.getAnimations().some((a) => a instanceof CSSTransition && a.playState === 'running')
async function settled(p, most) {
    const until = Date.now() + most
    await new Promise((r) => setTimeout(r, Math.min(most, FRAME)))
    while (Date.now() < until && (await p.evaluate(moving))) await new Promise((r) => setTimeout(r, 10))
}

// the page on the example data at w by h, its clock frozen, its errors collected
async function open(browser, url, w, h, theme, page, errors) {
    const ctx = await browser.newContext({
        viewport: { width: w, height: h },
        deviceScaleFactor: 1,
        colorScheme: theme,
        reducedMotion: 'reduce',
        timezoneId: 'Europe/Amsterdam',
        locale: 'en-GB',
    })
    const p = await ctx.newPage()
    p.on('pageerror', (e) => errors.push(e.message))
    p.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    await p.addInitScript(seeded)
    await pause(p)
    // the checker's waits on the frozen clock; the CSS transitions (a label's fade, a muted
    // mark) run on the real one, so a short real wait lets them end before the checks: a frame
    // or two, and longer only while one runs, up to the settle
    await p.exposeFunction('__advance', async (ms) => {
        await p.clock.runFor(Math.round(ms))
        await settled(p, Math.min(ms, +(process.env['SKEIN_SETTLE'] ?? 200)))
    })
    await p.exposeFunction('__shot', () => {})
    await p.goto(url + (page === 'home' ? '?demo=1' : 'p/northwind/?demo=1'))
    await p.waitForFunction(() => window.__skein && document.fonts.status === 'loaded', null, {
        timeout: 15000,
    })
    return { ctx, p }
}

// one of the checker's runs: every step's verdict on the example data, the page's errors
async function rules(browser, url, [name, w, h], theme, page) {
    const errors = [],
        { ctx, p } = await open(browser, url, w, h, theme, page, errors)
    const where = `rules ${page} ${name} ${theme}`
    await p.evaluate(harness)
    const out = await p
        .evaluate(page === 'home' ? 'HOMERUN()' : 'run()')
        .catch((e) => [{ name: 'threw', ok: false, err: e.message }])
    const bad = out.filter((x) => !x.ok)
    for (const x of bad) findings.push(`${where}: ${x.name} ${JSON.stringify(x).slice(0, 240)}`)
    if (page === 'project') {
        const miss = await p.evaluate(throughToLead)
        if (miss) findings.push(`${where}: ${miss}`)
    }
    await scan(p, where)
    for (const e of errors) findings.push(`${where}: page error ${e}`)
    await ctx.close()
    return out.length
}

// How many pixels of two screenshots differ by more than the browser's own noise. Two loads of
// one page can differ by a level or two on a rounded edge, fixed when the page is rastered and
// not by waiting (#243), so "the same page" is judged on what pixelmatch counts, which leaves
// anti-aliasing out, and not on the bytes.
const apart = (a, b) => {
    const x = PNG.sync.read(a),
        y = PNG.sync.read(b)
    if (x.width !== y.width || x.height !== y.height) return Infinity
    return pixelmatch(x.data, y.data, null, x.width, x.height, { threshold: 0.1 })
}

// the clock's pause two seconds after its install, as a loaded box can leave it, lands on the
// same moment and draws the same page as one straight after (#232). The control is a page
// drawn ten minutes on: the comparison that lets a rounded edge go must still see that.
async function paused(browser, url) {
    const draw = async (gap, later = 0) => {
        const ctx = await browser.newContext({
            viewport: { width: 390, height: 844 },
            deviceScaleFactor: 1,
            reducedMotion: 'reduce',
            timezoneId: 'Europe/Amsterdam',
            locale: 'en-GB',
        })
        const p = await ctx.newPage()
        await p.addInitScript(seeded)
        await pause(p, gap)
        await p.goto(url + 'p/northwind/?demo=1')
        await p.waitForFunction(() => window.__skein && document.fonts.status === 'loaded')
        if (later) await p.clock.runFor(later)
        const now = await p.evaluate(() => Date.now())
        const png = await p.screenshot({ animations: 'disabled', caret: 'hide' })
        await ctx.close()
        return { now, png }
    }
    try {
        // the first page in a browser can paint its marks before its images have settled
        await draw(0)
        const at = await draw(0),
            late = await draw(2000),
            on = await draw(0, 600_000)
        if (late.now !== T0 + 1000) findings.push(`clock: a late pause reads ${late.now - T0} ms past T0, not 1000`)
        const n = apart(late.png, at.png)
        if (n) findings.push(`clock: a late pause draws another page (${n} pixels)`)
        if (!apart(on.png, at.png)) findings.push('clock: a page drawn ten minutes on looks the same as at its pause, so the comparison sees nothing')
    } catch (e) {
        findings.push(`clock: ${e.message}`)
    }
}

// the ratchet's own case: a button with no name, in a page of its own, is found by axe and fails
// against an empty baseline, naming the button; the same page with the name does not
async function axeControl(browser) {
    const scanned = async (html) => {
        const ctx = await browser.newContext(),
            p = await ctx.newPage()
        await p.setContent(`<!doctype html><html lang="en"><title>t</title><main>${html}</main>`)
        const mine = {}
        const was = { ...found }
        await scan(p, 'control')
        mine.control = found.control ?? {}
        for (const k of Object.keys(found)) if (!(k in was)) delete found[k]
        delete found.control
        await ctx.close()
        return verdict(mine, {})
    }
    try {
        const bad = await scanned('<button id="nolabel"></button>')
        if (!bad.some((f) => /button-name/.test(f) && /#nolabel/.test(f)))
            findings.push(`axe: a button with no name is not found by name: ${JSON.stringify(bad)}`)
        const good = await scanned('<button id="named">Go</button>')
        if (good.length) findings.push(`axe: a named button is found: ${JSON.stringify(good)}`)
    } catch (e) {
        findings.push(`axe: its control threw ${e.message}`)
    }
}

// Fit shows the whole example fleet at about 100% at 1512 with the Overview open, and about
// 37% on a phone (v40): a board that needs less has grown too big
const FLOORS = [
    [1512, 945, 0.9],
    [390, 844, 0.35],
]
async function fitFloor(browser, url, [w, h, floor]) {
    const errors = [],
        { ctx, p } = await open(browser, url, w, h, 'light', 'project', errors)
    const ppu = await p.evaluate(async () => {
        const S = window.__skein
        S.setView('graph')
        if (innerWidth < 1100) S.setSnap('peek')
        else {
            S.setPanel(true)
            S.toOverview()
        }
        await window.__advance(300)
        document.getElementById('zfit').click()
        await window.__advance(800)
        return +S.state.ppu
    })
    if (!(ppu >= floor))
        findings.push(`fit ${w}x${h}: the example fleet's Fit is ${ppu.toFixed(3)}, under ${floor}`)
    for (const e of errors) findings.push(`fit ${w}x${h}: page error ${e}`)
    await ctx.close()
}

const [fleet, empty, unread, past, none, outsiders] = await Promise.all([
    machine('fleet', PORT),
    machine('empty', PORT && PORT + 1),
    machine('cswap-unread', PORT && PORT + 2),
    machine('cswap-past', PORT && PORT + 3),
    // no switcher folder at all
    machine('fleet', PORT && PORT + 4, { SKEIN_CSWAP_DIR: '/nonexistent/cswap' }),
    // four sessions outside acme's roster, one in each state the view serves (#1411)
    machine('outside', PORT && PORT + 5),
])
const cswap = { unread, past, none }
const browser = await chromium.launch()
const net = network()
let steps = 0
const read = tasks(fleet, empty, cswap, outsiders).length
try {
    const jobs = [...tasks(fleet, empty, cswap, outsiders)]
    for (const size of SIZES)
        for (const theme of THEMES)
            for (const page of ['project', 'home'])
                jobs.push(async (b) => {
                    const n = await rules(b, fleet.url, size, theme, page)
                    steps += n
                })
    // the widest of parity's sizes, where the panel's lifeline wraps: 8 px between its rows (#3564)
    jobs.push(async (b) => {
        const n = await rules(b, fleet.url, ['wide', 2560, 1440], 'light', 'project')
        steps += n
    })
    jobs.push((b) => paused(b, fleet.url))
    jobs.push((b) => axeControl(b))
    for (const f of FLOORS) jobs.push((b) => fitFloor(b, fleet.url, f))
    await pool(jobs, workers('page-tests', jobs.length), (job) => job(net.watch(browser)))
} finally {
    await browser.close()
    for (const m of [fleet, empty, unread, past, none, outsiders]) m.stop()
}
findings.push(...net.verdict(), ...networkControl())
findings.push(...judge(process.argv))
console.log(
    `page-tests: ${read} pages read from a machine, ${steps} of the checker's steps, ${findings.length} findings, in ${((Date.now() - t0) / 1000).toFixed(0)} s`,
)
for (const f of findings) console.log('  ' + f)
process.exit(findings.length ? 1 : 0)
