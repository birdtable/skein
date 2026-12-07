// make screens, the view's half: the pictures of skein view in docs/view.md, drawn by the browser from
// the binary's page on its example data (?demo=1, made-up names the private-names check
// passes), with the random numbers seeded and the clock frozen as make parity has them, so a
// fresh render of an unchanged page is the same picture to the pixel. Light and dark of each,
// as docs/images/view-<name>-<theme>.png, and docs/view.md's <picture> block between its
// view-screens markers.
//
//   node screens/shoot.mjs --build <url> [--write] [--dir <folder>]
//
// Two sets of pictures hold the page: the Mac's in docs/images, the design's truth and
// docs/view.md's, and Linux's in docs/images/linux, because the two draw glyphs with different
// rasterisers (CoreText, FreeType) and no launch flag closes that. On Linux this holds the page
// to the Linux set, and --write draws that set: a picture goes into it only when its difference
// from the Mac's is glyph edges, no run of 40 differing pixels in a row, else it is named in
// linux/pairs.json as skipped, with why. The manifest pairs each file with the hash of the Mac
// picture it was drawn against, and a repo test fails when either set moves without the other.
// SKEIN_SMOKE_SET=mac|linux picks the set where the platform would not.

// Without --write it renders each committed picture again and fails when one differs: the
// pictures are held to the page as the CLI's are held to the commands (internal/tooling/screens).

import { chromium } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { pause } from '../lib/harness.mjs'
import crypto from 'node:crypto'
import { pool, workers } from '../lib/workers.mjs'
import { launchOptions } from '../lib/chromium.mjs'

const arg = (k, d) => {
    const i = process.argv.indexOf('--' + k)
    return i > 0 ? process.argv[i + 1] : d
}
const BUILD = arg('build', 'http://127.0.0.1:7480/')
const WRITE = process.argv.includes('--write')
const ROOT = path.resolve(new URL('../..', import.meta.url).pathname)
const IMAGES = path.join(ROOT, 'docs/images')
const LINUX = (process.env.SKEIN_SMOKE_SET || (process.platform === 'linux' ? 'linux' : 'mac')) === 'linux'
const DIR = path.resolve(arg('dir', LINUX ? path.join(IMAGES, 'linux') : IMAGES))
const PAIRS = path.join(DIR, 'pairs.json')
const LONG_RUN = 40
const sha = (buf) => crypto.createHash('sha256').update(buf).digest('hex')
/** The share of a diff's red pixels that sit in a horizontal run of LONG_RUN or more: glyph edges have none. */
function longRuns(diff) {
    let red = 0, long = 0
    for (let y = 0; y < diff.height; y++) {
        let run = 0
        for (let x = 0; x <= diff.width; x++) {
            const i = (y * diff.width + x) * 4
            const r = x < diff.width && diff.data[i] === 255 && diff.data[i + 1] === 0 && diff.data[i + 2] === 0
            if (r) { run++; red++ } else { if (run >= LONG_RUN) long += run; run = 0 }
        }
    }
    return red ? long / red : 0
}
const VIEW_DOC = path.join(ROOT, 'docs', 'view.md')
// a picture's budget, by its area: these, drawn at 1x,
// keep under 0.37 bytes a pixel (about 480 KB at 1440×900, 120 KB on the phone)
const budget = ([w, h]) => Math.round(w * h * 0.37)

// what each picture shows, at which size, and how the page is brought there
// make verify's visual smoke set, and docs/view.md's pictures: six views at a phone and a PC,
// light and dark, each held to its committed picture to the pixel
const VIEWS = [
    { name: 'home', alt: 'The projects home: the machine, what needs you across every project, each project, and the capacity planner', url: '?demo=1', go: '' },
    { name: 'graph', alt: 'skein view: the fleet as a graph, you at the top, the hub, each team in its box, and the overview in the panel', url: 'p/northwind/?demo=1', go: "S.setView('graph'); S.toOverview()" },
    { name: 'agent', alt: 'An agent selected: its chain, reports and partners stay strong and the rest is muted, and the panel shows what it is doing', url: 'p/northwind/?demo=1', go: "S.setView('graph'); S.select('orbd', true)" },
    { name: 'chat', alt: 'Chat: a conversation between two agents, rebuilt from both transcripts, with its provenance', url: 'p/northwind/?demo=1', go: "S.setView('graph'); S.openChat({ key: 'p:list~bazaar' })" },
    { name: 'replay', alt: 'Replay: the fleet as it was two hours ago, the scrubber amber, every number as of then', url: 'p/northwind/?demo=1', go: "S.setView('graph'); S.showAt(S.time().NOWM - 170); S.toOverview()" },
    { name: 'list', alt: 'The list: every agent by team, what it is doing, for how long, its context and messages', url: 'p/northwind/?demo=1', go: "S.setView('list'); S.toOverview()" },
]
const SHOTS = [
    ...VIEWS.map((v) => ({ ...v, size: [1440, 900] })),
    ...VIEWS.map((v) => ({ ...v, name: 'phone-' + v.name, alt: 'On a phone: ' + v.alt[0].toLowerCase() + v.alt.slice(1), size: [390, 844] })),
]

async function shoot(browser, s, theme) {
    const [w, h] = s.size
    const ctx = await browser.newContext({ viewport: { width: w, height: h }, deviceScaleFactor: 1, colorScheme: theme, reducedMotion: 'reduce', timezoneId: 'Europe/Amsterdam', locale: 'en-GB' })
    const page = await ctx.newPage()
    await page.addInitScript(() => {
        let t = 20261021
        Math.random = () => {
            t = (t + 0x6d2b79f5) >>> 0
            let r = Math.imul(t ^ (t >>> 15), 1 | t)
            r = (r + Math.imul(r ^ (r >>> 7), 61 | r)) ^ r
            return ((r ^ (r >>> 14)) >>> 0) / 4294967296
        }
    })
    await pause(page)
    await page.goto(BUILD + s.url)
    await page.waitForFunction(() => window.__skein && document.fonts.status === 'loaded', null, { timeout: 15000 })
    if (s.go) await page.evaluate(`(() => { const S = window.__skein; ${s.go} })()`)
    await page.clock.runFor(1000)
    await page.waitForTimeout(400)
    await page.evaluate(() =>
        document.querySelectorAll('select').forEach((x) => {
            const d = x.style.display
            x.style.display = 'none'
            void x.offsetHeight
            x.style.display = d
        }),
    )
    const png = await page.screenshot({ animations: 'disabled', caret: 'hide' })
    await ctx.close()
    return png
}

// the smallest PNG pngjs writes for a picture: its deflate at the highest level
const small = (buf) => PNG.sync.write(PNG.sync.read(buf), { deflateLevel: 9, filterType: -1 })

const browser = await chromium.launch(launchOptions())
const bad = []
const held = []
const manifest = { pictures: {}, skipped: {} }
let skipped = {}
if (LINUX && !WRITE)
    try {
        skipped = JSON.parse(fs.readFileSync(PAIRS, 'utf8')).skipped
    } catch (e) {
        bad.push(`${path.relative(ROOT, PAIRS)} cannot be read: ${e.message}`)
    }
/** The Linux set's picture: kept when it differs from the Mac's in glyph edges only, else named as skipped. */
function drawLinux(name, png) {
    const macFile = path.join(IMAGES, name)
    if (!fs.existsSync(macFile)) return bad.push(`${name}: no Mac picture to be drawn against`)
    const mac = fs.readFileSync(macFile), a = PNG.sync.read(mac), b = PNG.sync.read(png)
    if (a.width !== b.width || a.height !== b.height) {
        manifest.skipped[name] = `${b.width}x${b.height} here, ${a.width}x${a.height} on the Mac`
        return
    }
    const diff = new PNG({ width: a.width, height: a.height })
    pixelmatch(a.data, b.data, diff.data, a.width, a.height, { threshold: 0.1 })
    const share = longRuns(diff)
    if (share > 0) {
        manifest.skipped[name] = `${(share * 100).toFixed(1)}% of its difference from the Mac's is in runs of ${LONG_RUN} pixels or more: layout, not glyph edges`
        return
    }
    fs.mkdirSync(DIR, { recursive: true })
    fs.writeFileSync(path.join(DIR, name), png)
    manifest.pictures[name] = { mac: sha(mac), linux: sha(png) }
}
const t0 = Date.now()
const jobs = SHOTS.flatMap((s) => ['light', 'dark'].map((theme) => ({ s, theme })))
await pool(jobs, workers('screens', jobs.length), async ({ s, theme }) => {
    const file = path.join(DIR, `view-${s.name}-${theme}.png`)
    const png = small(await shoot(browser, s, theme))
    const most = budget(s.size)
    if (png.length > most) bad.push(`${path.basename(file)}: ${png.length} bytes, over its budget of ${most}`)
    const name = path.basename(file)
    if (LINUX && WRITE) return drawLinux(name, png)
    if (LINUX && skipped[name]) return held.push(`${name} is not held on Linux: ${skipped[name]}`)
    if (WRITE) return fs.writeFileSync(file, png)
    // a picture not committed is a failure: the smoke set is only as good as its baselines
    if (!fs.existsSync(file)) return bad.push(`${path.basename(file)} is not committed: make screens draws it`)
    const a = PNG.sync.read(fs.readFileSync(file)), b = PNG.sync.read(png)
    if (a.width !== b.width || a.height !== b.height) return bad.push(`${path.basename(file)} is ${a.width}x${a.height}, a fresh render is ${b.width}x${b.height}: make screens`)
    const diff = process.env.SKEIN_SMOKE_DIFFS ? new PNG({ width: a.width, height: a.height }) : null
    const n = pixelmatch(a.data, b.data, diff?.data ?? null, a.width, a.height, { threshold: 0.1 })
    // SKEIN_SMOKE_DIFFS=<folder>: what a failing picture drew and where it differs, to look at
    if (n && diff) {
        fs.mkdirSync(process.env.SKEIN_SMOKE_DIFFS, { recursive: true })
        const stem = path.join(process.env.SKEIN_SMOKE_DIFFS, path.basename(file, '.png'))
        fs.writeFileSync(`${stem}.actual.png`, png)
        fs.writeFileSync(`${stem}.diff.png`, PNG.sync.write(diff))
    }
    if (n) bad.push(`${path.basename(file)} differs from its committed picture in ${n} pixels: the page drifted, or make screens after a reviewed change`)
})
await browser.close()
if (LINUX && WRITE) {
    const sorted = (o) => Object.fromEntries(Object.keys(o).sort().map((k) => [k, o[k]]))
    fs.writeFileSync(PAIRS, JSON.stringify({ pictures: sorted(manifest.pictures), skipped: sorted(manifest.skipped) }, null, 4) + '\n')
    for (const [n, why] of Object.entries(manifest.skipped)) console.log(`screens: ${n} is skipped on Linux: ${why}`)
}
for (const h of held) console.log('screens: ' + h)

// docs/view.md's block, between its markers: each picture, dark and light,
// its paths from docs/; the page shows the PC's six and the phone's list and graph
const block = SHOTS.filter((s) => s.size[0] > 700 || ['phone-list', 'phone-graph'].includes(s.name)).map((s) => {
    const src = (t) => `images/view-${s.name}-${t}.png`
    return `<p align="center"><picture>\n  <source media="(prefers-color-scheme: dark)" srcset="${src('dark')}">\n  <source media="(prefers-color-scheme: light)" srcset="${src('light')}">\n  <img src="${src('light')}" width="${s.size[0] < 700 ? 390 : 760}" alt="${s.alt}">\n</picture></p>`
}).join('\n\n')
const doc = fs.readFileSync(VIEW_DOC, 'utf8')
// the block may be empty: the markers on two lines with nothing between
const re = /(<!-- view-screens -->\n)[^]*?(<!-- \/view-screens -->)/
if (WRITE && !LINUX && DIR === IMAGES && re.test(doc)) fs.writeFileSync(VIEW_DOC, doc.replace(re, `$1${block}\n$2`))

for (const b of bad) console.error('screens: ' + b)
const took = `${((Date.now() - t0) / 1000).toFixed(0)} s`
const left = LINUX ? Object.keys(WRITE ? manifest.skipped : skipped).length : 0
const kept = jobs.length - left
const aside = left ? `, ${left} not held on Linux` : ''
console.log(bad.length ? `screens: ${bad.length} problems (${took})` : WRITE ? `screens: ${kept} pictures written to ${path.relative(ROOT, DIR)}${aside} (${took})` : `screens: all ${kept} pictures held for this set are their committed pictures${aside} (${took})`)
process.exit(bad.length ? 1 : 0)
