// The page while it reads, in real mode against the stand-in contract under /skein, with the
// stand-in's answers held back route by route (a slow `claude agents` behind them): every
// region is its skeleton until its own answer is in, then its values in the same boxes; one
// slow request keeps only its own region waiting; after 10 s that region says which request
// it waits for; a failed request shows the contract's message and a Retry that reads it again;
// and the re-reads a change sets off never bring a skeleton back.
import { expect, test, type Page, type Route } from '@playwright/test'
import { watch } from '../lib/checks.ts'

type Gate = { release(): void; count(): number }
// holds every request to a route until released
async function hold(page: Page, glob: string): Promise<Gate> {
    let open = false,
        n = 0
    const waiting: Route[] = []
    await page.route(glob, async (route) => {
        n++
        if (open) return route.fallback()
        waiting.push(route)
    })
    return {
        release() {
            open = true
            for (const r of waiting.splice(0)) void r.fallback()
        },
        count: () => n,
    }
}
// the boxes of the regions that must not move when their values arrive
const boxes = (page: Page, sel: string[]): Promise<Record<string, number[]>> =>
    page.evaluate((sel) => {
        const out: Record<string, number[]> = {}
        for (const s of sel) {
            const e = document.querySelector(s)
            if (!e || !e.getClientRects().length) continue
            const r = e.getBoundingClientRect()
            out[s] = [r.x, r.y, r.width, r.height].map((v) => Math.round(v))
        }
        return out
    }, sel)
// the page's own layout-shift score from the moment it starts
// the boxes are measured still: the sheet's height and the shimmer would otherwise be caught
// moving (with motion, the sheet goes from the skeleton's height to the same height)
const cls = async (page: Page): Promise<void> => {
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.addInitScript(() => {
        const w = window as unknown as { __cls: number }
        w.__cls = 0
        new PerformanceObserver((l) => {
            for (const e of l.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) if (!e.hadRecentInput) w.__cls += e.value
        }).observe({ type: 'layout-shift', buffered: true })
    })
}
const score = (page: Page): Promise<number> => page.evaluate(() => (window as unknown as { __cls: number }).__cls)
const STILL = ['#top', '#content', '#scrub', '#panel', '#track', '#ihead']

test('a project: the skeleton, then its values in the same boxes', async ({ page }) => {
    const errs = watch(page)
    await cls(page)
    const snap = await hold(page, '**/api/v1/p/acme/snapshot')
    await page.goto('p/acme/')
    await expect(page.locator('body[data-sk] #world .skzone')).toHaveCount(4)
    await expect(page.locator(await page.evaluate(() => (innerWidth < 700 ? '#list .sk-arow' : '#world .skzone'))).first()).toBeVisible()
    await expect(page.locator('#ihead .sk').first()).toBeVisible()
    await expect(page.locator('#track')).toHaveClass(/sk-track/)
    const text = await page.locator('body').innerText()
    expect(text).not.toMatch(/northwind|mock-up|building|example data/i)
    await page.evaluate(() => document.fonts.ready)
    const before = await boxes(page, STILL)
    snap.release()
    await page.waitForFunction(() => !document.body.dataset['sk'] && !!(window as unknown as { __skein?: unknown }).__skein)
    await expect(page.locator('#world .bird').first()).toBeAttached()
    await expect(page.locator('#sum1')).toHaveText(/\d+ running/)
    expect(Object.keys(before).length, 'the regions measured').toBe(STILL.length)
    expect(await boxes(page, STILL)).toEqual(before)
    expect(await score(page)).toBeLessThan(0.1)
    expect(errs.filter((e) => !/the stand-in has no/.test(e))).toEqual([])
})

test('the home: the skeleton, then its values in the same boxes', async ({ page }) => {
    await cls(page)
    const home = await hold(page, '**/api/v1/projects')
    await page.goto('./')
    await expect(page.locator('body[data-sk] #home .mstrip .mtile')).toHaveCount(4)
    // the registry answers at once: its names, each reading, with the card that says so
    await expect(page.locator('body[data-sk] #home .lcard')).toBeVisible()
    await expect(page.locator('#home .ptable tbody tr')).toHaveCount(2)
    expect(await page.locator('body').innerText()).not.toMatch(/northwind|wagtail|mock-up|example data|No projects yet/i)
    // the registry's first read holds the boxes Home fills: its cards, the Needs-you heading,
    // the projects table with its columns, and Capacity's place (#262)
    const tiles = await page.locator('#home .mstrip .mtile').count()
    const sel = ['#top', '#home', '#home .mstrip', ...Array.from({ length: tiles }, (_, i) => `#home .mstrip .mtile:nth-child(${i + 1})`), '#home .hwrap > section:nth-of-type(1) h2', '#home .twrap', '#home .capacity']
    const cols = (): Promise<number> => page.locator('#home .ptable thead th').count()
    const before = await boxes(page, sel)
    const colsBefore = await cols()
    expect(Object.keys(before).length, 'the regions held while reading').toBe(sel.length)
    home.release()
    await page.waitForFunction(() => !document.body.dataset['sk'])
    await expect(page.locator('#home .ptable tr.prow a').first()).toBeVisible()
    // a held slot whose holder could not be read is a line in the first tile, and the slots are
    // read with Home, not with the registry: the line cannot be held a place without guessing
    // that one is unread. It arrives, then the rest is measured without it: on one column it
    // is the one thing that moves the strip and what stands under it
    await expect(page.locator('#home .mtile .mnl').first()).toBeVisible()
    await page.locator('#home .mnl').evaluateAll((els) => els.forEach((el) => ((el as HTMLElement).style.display = 'none')))
    const after = await boxes(page, sel)
    // above Needs you nothing moves, the tiles' height included
    for (const s of sel.slice(0, 3 + tiles + 1)) expect(after[s], s).toEqual(before[s])
    // the table keeps its columns and its width; how far down it stands is how many need you,
    // which only Home reads
    expect(await cols(), "the projects table's columns").toBe(colsBefore)
    expect(after['#home .twrap']?.[2], "the projects table's width").toBe(before['#home .twrap']?.[2])
    expect(await score(page)).toBeLessThan(0.1)
})

test('a slow request keeps only its own region waiting, and says which after 10 s', async ({ page }) => {
    await page.clock.install()
    const msgs = await hold(page, '**/api/v1/p/acme/activity**')
    await page.goto('p/acme/')
    await page.waitForFunction(() => !document.body.dataset['sk'] && !!(window as unknown as { __skein?: unknown }).__skein)
    // the rest is in: the graph, the header, the overview
    await expect(page.locator('#world .bird').first()).toBeAttached()
    await expect(page.locator('#sum1')).toHaveText(/\d+ running/)
    await page.evaluate(() => (window as unknown as { __skein: { openChat(o: object): void } }).__skein.openChat({}))
    await expect(page.locator('#ibody .convs .sk').first()).toBeVisible()
    await expect(page.locator('#ibody .sknote')).toHaveCount(0)
    await page.clock.runFor(11_000)
    await page.evaluate(() => (window as unknown as { __skein: { openChat(o: object): void } }).__skein.openChat({}))
    await expect(page.locator('#ibody .sknote')).toContainText('Still reading the messages (api/v1/p/…/activity) (claude agents is slow)')
    msgs.release()
    await expect(page.locator('#ibody .sknote')).toHaveCount(0)
    await expect(page.locator('#ibody .convs .sk')).toHaveCount(0)
})

test('a failed request shows the contract message, and Retry reads it again', async ({ page }) => {
    const errs = watch(page)
    let fail = true
    await page.route('**/api/v1/p/acme/timeline', (route) =>
        fail ? route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ schema: 1, error: 'claude agents --json timed out after 20s' }) }) : route.fallback(),
    )
    await page.goto('p/acme/')
    await page.waitForFunction(() => !!(window as unknown as { __skein?: unknown }).__skein)
    const note = page.locator('#tracknote')
    await expect(note).toBeVisible()
    await expect(note).toContainText('claude agents --json timed out after 20s')
    await expect(page.locator('#track')).not.toHaveClass(/sk-track/)
    fail = false
    await note.getByRole('button', { name: 'Retry' }).click()
    await expect(note).toBeHidden()
    await expect(page.locator('#track')).not.toHaveClass(/sk-track/)
    expect(errs.filter((e) => !/the stand-in has no|503/.test(e))).toEqual([])
})

test('a request that fails twice is asked again on its own, 5 s then 10 s, with no click (#183)', async ({ page }) => {
    const errs = watch(page)
    let asked = 0
    await page.clock.install()
    await page.route('**/api/v1/p/acme/timeline', (route) =>
        ++asked <= 2
            ? route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ schema: 1, error: 'claude agents --json timed out after 20s' }) })
            : route.fallback(),
    )
    await page.goto('p/acme/')
    await page.waitForFunction(() => !!(window as unknown as { __skein?: unknown }).__skein)
    const note = page.locator('#tracknote')
    await expect(note).toContainText('timed out after 20s')
    await page.clock.runFor(4_000)
    expect(asked).toBe(1)
    await page.clock.runFor(1_500)
    await expect.poll(() => asked).toBe(2)
    await expect(note).toContainText('timed out after 20s')
    await page.clock.runFor(9_000)
    expect(asked).toBe(2)
    await page.clock.runFor(1_500)
    await expect(note).toBeHidden()
    expect(asked).toBe(3)
    expect(errs.filter((e) => !/the stand-in has no|503/.test(e))).toEqual([])
})

test('a re-read after a change never brings a skeleton back', async ({ page }) => {
    await page.goto('p/acme/')
    await page.waitForFunction(() => !!(window as unknown as { __skein?: unknown }).__skein)
    await expect(page.locator('#world .bird').first()).toBeAttached()
    // from here, anything that draws a skeleton is a flash
    await page.evaluate(() => {
        const w = window as unknown as { __flash: number }
        w.__flash = 0
        new MutationObserver((ms) => {
            for (const m of ms) for (const n of m.addedNodes) if (n instanceof Element && (n.matches('.sk, .skzone, .sknote') || n.querySelector('.sk, .skzone, .sknote'))) w.__flash++
        }).observe(document.body, { subtree: true, childList: true })
    })
    const reads = (): Promise<number> => page.evaluate(async () => (await (await fetch('../../_stand-in/stats')).json()).snapshot as number)
    const was = await reads()
    // the stand-in's stream sends a change, then ends; the page reads again on each, the second
    // about 1.5 s in, after its reconnect: asked every 100 ms, not on poll's own 100, 250, 500
    // and then 1000 ms, which could miss it by most of a second
    await expect.poll(reads, { timeout: 15_000, intervals: [100] }).toBeGreaterThan(was + 1)
    await page.waitForTimeout(500)
    expect(await page.evaluate(() => (window as unknown as { __flash: number }).__flash)).toBe(0)
    await expect(page.locator('body[data-sk]')).toHaveCount(0)
})
