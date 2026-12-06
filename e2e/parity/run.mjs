// make parity: the built page against the approved design, step for step. The reference
// (site/test/reference/view.html) and the binary's page on ?demo=1 are opened side by side,
// with the same seeded random numbers, the same frozen clock, motion reduced and animations
// stopped; the design's own checker (site/test/reference/harness.html) drives both through its
// matrix, and after every step both are photographed and measured. A step passes when the
// pictures differ by no more than 0.01% of their pixels with no cluster of differences over
// 4 px, the key elements' boxes are within 0.5 px and their type, colours and text are the
// same, and the view's state is the same. The report is written to parity-report/.
//
//   node parity/run.mjs --build <url of skein view> --ref <url of site/> [--only 1440x900]
//       [--workers N] [--quick] [--steps a,b]
//
// The cases, one per size and theme, are shards run side by side against the one binary and
// the one reference server scripts/view-run started, on a fixed number of workers
// (lib/workers.mjs; --workers or SKEIN_WORKERS to set it). Each case keeps its own
// two browser contexts, as each freezes its own clock. --quick is make parity-quick's: 390×844 and
// 1440×900, light, with --steps naming the regions changed. It is for iterating, never
// enough to merge: only the full run is.

import { chromium, webkit } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { pool, workers } from '../lib/workers.mjs'
import { harness, pause, seeded } from '../lib/harness.mjs'
import { BOUND, engines, guarded, within } from '../lib/bound.mjs'

const arg = (k, d) => {
    const i = process.argv.indexOf('--' + k)
    return i > 0 ? process.argv[i + 1] : d
}
const BUILD = arg('build', 'http://127.0.0.1:7461/')
const REF = arg('ref', 'http://127.0.0.1:7463/')
const OUT = path.resolve(arg('out', 'parity-report'))
const ONLY = arg('only', '')
const STEPS = arg('steps', process.env.PARITY_STEPS ?? '')
const QUICK = process.argv.includes('--quick')
// the cases a full run covers, each size by each theme, the home's sizes and the page while it
// reads: a file of its own, which the parity stamp holds (#3566), so a new size is a change the
// full parity must pass before verify is green again
const MATRIX = JSON.parse(fs.readFileSync(new URL('./matrix.json', import.meta.url), 'utf8'))
const SIZES = MATRIX.sizes
const THEMES = MATRIX.themes
// the elements whose geometry and type are compared, at every step
const KEYS = [
    '#top', '#projbtn', '#sumbtn', '#livebox', '.tools', '#content', '#panel', '#ihead', '#ihead h2',
    '#ihead .st', '.tabs', '#ibody', '#scrub', '#play', '#presets', '#track', '#range', '#brush',
    '.zoom', '#crumbs', '#morehint', '#toast', '#list', '#home', '#tip', '.pop:not([hidden])',
    '#world .bird text.name', '#world text.zlbl', '#world .opnode text', '#speed', '#speed2', '#scrub select',
]


function load(file) {
    return PNG.sync.read(fs.readFileSync(file))
}
// the largest box of touching differing pixels, in px
function clusters(mask, w, h) {
    const seen = new Uint8Array(w * h)
    let worst = 0
    for (let i = 0; i < w * h; i++) {
        if (!mask[i] || seen[i]) continue
        let x0 = w, y0 = h, x1 = 0, y1 = 0
        const st = [i]
        seen[i] = 1
        while (st.length) {
            const j = st.pop(), x = j % w, y = (j / w) | 0
            x0 = Math.min(x0, x); x1 = Math.max(x1, x); y0 = Math.min(y0, y); y1 = Math.max(y1, y)
            for (const k of [j - 1, j + 1, j - w, j + w]) {
                if (k < 0 || k >= w * h || seen[k] || !mask[k]) continue
                if ((k === j - 1 && x === 0) || (k === j + 1 && x === w - 1)) continue
                seen[k] = 1
                st.push(k)
            }
        }
        worst = Math.max(worst, x1 - x0 + 1, y1 - y0 + 1)
    }
    return worst
}

async function side(browser, url, [w, h], theme, dir, sk = false) {
    // a browser that stops answering is bounded, and its case unread
    const ctx = await within(browser.newContext({ viewport: { width: w, height: h }, deviceScaleFactor: 1, colorScheme: theme, reducedMotion: 'reduce', timezoneId: 'Europe/Amsterdam', locale: 'en-GB' }), BOUND, 'newContext')
    const page = await within(ctx.newPage(), BOUND, 'newPage')
    const shots = []
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    await page.addInitScript(() => (window.__markupCheck = true))
    await page.addInitScript(seeded)
    await pause(page)
    // the page's timers run on the frozen clock; CSS transitions run on the real one, so a wait
    // also lets those settle before anything is measured
    await page.exposeFunction('__advance', async (ms) => {
        await page.clock.runFor(Math.round(ms))
        await new Promise((r) => setTimeout(r, Math.min(ms, 350)))
    })
    await page.exposeFunction('__shot', async (name) => {
        const file = path.join(dir, `${shots.length.toString().padStart(2, '0')}-${name}.png`)
        // Chrome keeps a native select's paint from before the fonts loaded, or from before it
        // moved by a subpixel, until something lays it out again; both sides are laid out
        // again the same way before each photograph, so neither shows an old paint
        await page.evaluate(() =>
            document.querySelectorAll('select').forEach((s) => {
                const d = s.style.display
                s.style.display = 'none'
                void s.offsetHeight
                s.style.display = d
            }),
        )
        await page.screenshot({ path: file, animations: 'disabled', caret: 'hide' })
        const dom = await page.evaluate(measure, KEYS)
        shots.push({ name, file, dom })
    })
    await page.goto(url)
    // the skeleton never finishes reading: it is drawn when the page marks it so
    if (sk) await page.waitForFunction(() => document.body.dataset.sk === '1' && document.fonts.status === 'loaded', null, { timeout: 15000 })
    else await page.waitForFunction(() => window.__skein && document.fonts.status === 'loaded', null, { timeout: 15000 })
    await page.evaluate(() => document.fonts.ready)
    if (!sk) await page.evaluate(harness)
    return { ctx, page, shots, errors }
}

// what the person would see of each key element: its box, its type and colours, its text
function measure(keys) {
    const S = window.__skein
    const out = {}
    for (const k of keys) {
        // what is drawn: an element with no box is not part of the picture
        out[k] = [...document.querySelectorAll(k)].filter((e) => { const r = e.getBoundingClientRect(); return r.width || r.height }).slice(0, 60).map((e) => {
            const r = e.getBoundingClientRect(), c = getComputedStyle(e)
            return { x: r.x, y: r.y, w: r.width, h: r.height, fs: c.fontSize, fw: c.fontWeight, ff: c.fontFamily, fg: c.color, bg: c.backgroundColor, bd: c.borderColor + ' ' + c.borderWidth, op: c.opacity, vis: c.visibility, disp: c.display, text: (r.width || r.height ? (e.innerText ?? e.textContent ?? '') : '').trim().replace(/\s+/g, ' ').slice(0, 80) }
        })
    }
    const st = S ? S.state : {}
    const t = S ? S.time() : {}
    const q = new URLSearchParams(location.search)
    const proj = location.pathname.match(/\/p\/([^/]+)\//)?.[1] ?? q.get('project') ?? ''
    out.$state = { mode: st.mode, selected: st.selected, panelOpen: st.panelOpen, snap: st.snap, view: st.view, LOD: document.getElementById('graph')?.hidden ? null : st.LOD, ppu: document.getElementById('graph')?.hidden ? null : st.ppu && +st.ppu.toFixed(4), T: t.scrubM, past: t.past, W: t.W, WINK: t.WINK, DS: t.DS, DE: t.DE, project: decodeURIComponent(proj), agent: q.get('agent'), panel: !document.getElementById('panel')?.hidden, pops: [...document.querySelectorAll('.pop')].filter((p) => !p.hidden).map((p) => p.id) }
    return out
}

function compareDom(a, b) {
    const diffs = []
    for (const k of Object.keys(a)) {
        if (k === '$state') {
            for (const f of Object.keys(a.$state)) if (JSON.stringify(a.$state[f]) !== JSON.stringify(b.$state[f])) diffs.push(`state.${f}: ${JSON.stringify(a.$state[f])} vs ${JSON.stringify(b.$state[f])}`)
            continue
        }
        const A = a[k], B = b[k] || []
        if (A.length !== B.length) diffs.push(`${k}: ${A.length} vs ${B.length} elements`)
        for (let i = 0; i < Math.min(A.length, B.length); i++) {
            for (const f of ['x', 'y', 'w', 'h']) if (Math.abs(A[i][f] - B[i][f]) > 0.5) diffs.push(`${k}[${i}].${f}: ${A[i][f].toFixed(1)} vs ${B[i][f].toFixed(1)}`)
            for (const f of ['fs', 'fw', 'ff', 'fg', 'bg', 'bd', 'op', 'vis', 'disp', 'text']) if (A[i][f] !== B[i][f]) diffs.push(`${k}[${i}].${f}: ${JSON.stringify(A[i][f])} vs ${JSON.stringify(B[i][f])}`)
        }
    }
    return diffs
}

// both engines on the full run, Chromium alone on the quick one (--engines to choose)
const ENGINES = arg('engines', QUICK ? 'chromium' : 'chromium,webkit').split(',')
const eng = engines((e) => ({ chromium, webkit })[e].launch())
await Promise.all(ENGINES.map((e) => eng.get(e)))
fs.rmSync(OUT, { recursive: true, force: true })
fs.mkdirSync(OUT, { recursive: true })
const results = []
const cases = []
for (const s of SIZES) for (const th of THEMES) cases.push({ size: s, theme: th, page: 'project' })
for (const s of MATRIX.home) for (const th of THEMES) cases.push({ size: s, theme: th, page: 'home' })
// the page while it reads (?slow=1): a phone and a PC, light and dark, a project and the home
for (const s of MATRIX.skeleton) for (const th of THEMES) for (const p of ['project', 'home']) cases.push({ size: s, theme: th, page: p, sk: true })
const quick = (c) => c.theme === 'light' && [390, 1440].includes(c.size[0]) && [844, 900].includes(c.size[1]) && c.page === 'project'
const todo = ENGINES.flatMap((engine) => cases.filter((c) => !QUICK || quick(c)).map((c) => ({ ...c, engine })))
const byCase = todo.map(() => [])
const tagOf = (c) => `${c.engine}-${c.sk ? 'skeleton-' : ''}${c.page}-${c.size[0]}x${c.size[1]}-${c.theme}`
async function runCase(c, results, browser) {
    const tag = tagOf(c)
    if (ONLY && !tag.includes(ONLY)) return
    const dir = path.join(OUT, tag)
    fs.mkdirSync(path.join(dir, 'ref'), { recursive: true })
    fs.mkdirSync(path.join(dir, 'build'), { recursive: true })
    const slow = c.sk ? '&slow=1' : ''
    const refURL = REF + 'test/reference/view.html' + (c.page === 'home' ? '?project=' : '?project=northwind') + slow
    const buildURL = BUILD + (c.page === 'home' ? '?demo=1' : 'p/northwind/?demo=1') + slow
    const [r, b] = await Promise.all([side(browser, refURL, c.size, c.theme, path.join(dir, 'ref'), c.sk), side(browser, buildURL, c.size, c.theme, path.join(dir, 'build'), c.sk)])
    if (c.sk) {
        await Promise.all([r.page.evaluate(() => window.__shot('skeleton')), b.page.evaluate(() => window.__shot('skeleton'))])
    }
    const only = STEPS ? JSON.stringify(STEPS.split(',')) : 'undefined'
    const call = c.page === 'home' ? 'HOMERUN()' : `run(${only})`
    // the home's checker photographs nothing of its own: one photograph before and after it
    if (c.page === 'home' && !c.sk) await Promise.all([r.page.evaluate(() => window.__shot('home')), b.page.evaluate(() => window.__shot('home'))])
    const [ra, ba] = c.sk ? [[], []] : await Promise.all([r.page.evaluate(call).catch((e) => [{ name: 'threw', err: [e.message] }]), b.page.evaluate(call).catch((e) => [{ name: 'threw', err: [e.message] }])])
    if (c.page === 'home' && !c.sk) await Promise.all([r.page.evaluate(() => window.__shot('home-after')), b.page.evaluate(() => window.__shot('home-after'))])
    const n = Math.min(r.shots.length, b.shots.length)
    for (let i = 0; i < Math.max(r.shots.length, b.shots.length); i++) {
        const R = r.shots[i], B = b.shots[i]
        const row = { case: tag, step: (R || B).name, i }
        if (!R || !B || R.name !== B.name) {
            row.fail = ['the steps differ: ' + (R && R.name) + ' vs ' + (B && B.name)]
            results.push(row)
            continue
        }
        const A = load(R.file), Z = load(B.file)
        const { width: w, height: h } = A
        const diff = new PNG({ width: w, height: h })
        const px = pixelmatch(A.data, Z.data, diff.data, w, h, { threshold: 0.1 })
        const mask = new Uint8Array(w * h)
        for (let k = 0; k < w * h; k++) mask[k] = diff.data[k * 4] === 255 && diff.data[k * 4 + 1] === 0 ? 1 : 0
        const worst = px ? clusters(mask, w, h) : 0
        const dom = compareDom(R.dom, B.dom)
        row.px = px
        row.pct = (px / (w * h)) * 100
        row.cluster = worst
        row.dom = dom.slice(0, 40)
        row.fail = []
        if (row.pct > 0.01) row.fail.push(`${px} px differ (${row.pct.toFixed(3)}%)`)
        if (worst > 4) row.fail.push(`a cluster of ${worst} px`)
        if (dom.length) row.fail.push(`${dom.length} geometry, type or state differences`)
        if (row.fail.length) fs.writeFileSync(path.join(dir, `${R.name}.diff.png`), PNG.sync.write(diff))
        results.push(row)
    }
    // the checker's own verdict on the build: every harness check must pass there too
    const bad = (ba || []).filter((x) => !x.ok)
    results.push({ case: tag, step: 'harness', fail: bad.map((x) => x.name + ': ' + JSON.stringify(x).slice(0, 300)), refFails: (ra || []).filter((x) => !x.ok).map((x) => x.name), errors: b.errors.slice(0, 5) })
    void n
    await within(r.ctx.close(), BOUND, 'a context close')
    await within(b.ctx.close(), BOUND, 'a context close')
}
// the shards, as many at a time as there are workers, each writing its own rows
const t0 = Date.now()
const WORKERS = +arg('workers', 0) || workers('parity', todo.length)
const unread = []
await pool(todo, WORKERS, (c, i) => guarded({ ...c, tag: tagOf(c) }, eng, (browser) => runCase(c, byCase[i], browser), unread))
results.push(...byCase.flat())
// a case not read is a failure, never a pass: the run can't stamp with one
for (const u of unread) results.push({ case: u.case, step: 'unread', fail: [`not read: ${u.why}`] })
await eng.close()
const failed = results.filter((x) => x.fail && x.fail.length)
fs.writeFileSync(path.join(OUT, 'results.json'), JSON.stringify(results, null, 1))
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => '&#' + c.charCodeAt(0) + ';')
fs.writeFileSync(
    path.join(OUT, 'index.html'),
    `<!doctype html><meta charset="utf-8"><title>parity</title><style>body{font:13px system-ui;margin:16px}td{border-top:1px solid #ddd;padding:4px 8px;vertical-align:top}.bad{color:#b91c1c}</style><h1>${failed.length ? failed.length + ' differences' : '0 differences'}</h1><table>${results.map((x) => `<tr><td>${esc(x.case)}</td><td>${esc(x.step)}</td><td>${x.px ?? ''}</td><td class="${x.fail?.length ? 'bad' : ''}">${esc((x.fail || []).join('; '))}${x.dom?.length ? '<br>' + x.dom.map(esc).join('<br>') : ''}</td></tr>`).join('')}</table>`,
)
console.log(`${results.length} comparisons, ${failed.length} with differences, ${todo.length} cases on ${WORKERS} workers in ${((Date.now() - t0) / 1000).toFixed(0)} s; report: ${OUT}/index.html`)
if (QUICK) console.log('parity-quick: a subset for iterating, NOT sufficient for merge: a design change needs the full make parity')
if (unread.length) console.log(`${unread.length} cases not read, so this run is no pass: ${unread.map((u) => u.case).join(', ')}`)
for (const f of failed.slice(0, 30)) console.log(`  ${f.case} ${f.step}: ${f.fail.join('; ')}${f.dom?.length ? ' | ' + f.dom.slice(0, 4).join(' | ') : ''}`)
// a full pass is recorded (scripts/parity-stamp): make verify holds the reference to it
if (!failed.length && !QUICK && !ONLY && !STEPS && ENGINES.length === 2) execFileSync('go', ['tool', '-modfile=tools/task.mod', 'task', 'parity-stamp-write', `COMPARISONS=${results.length}`], { cwd: new URL('../..', import.meta.url).pathname, stdio: 'inherit' })
process.exit(failed.length ? 1 : 0)
