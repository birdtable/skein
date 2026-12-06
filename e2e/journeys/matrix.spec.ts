// The approved design's matrix, every interaction its checker drives, on the built page with
// the example data (?demo=1), under the /skein prefix: after each step the checker's checks
// (spacing, overlap, overflow, contrast, tap targets, NaN, the canvas's labels and lines).
// make parity runs the same matrix against the design itself; this runs it on real devices.
import { expect, test } from '@playwright/test'
import { freeze, load, run, watch } from '../lib/checks.ts'

test('every interaction of the approved matrix leaves the page clean', async ({ page }) => {
    const errs = watch(page)
    await freeze(page)
    await page.goto('p/northwind/?demo=1')
    await load(page, true)
    const out = await run(page, 'run')
    const fails = out.filter((s) => !s.ok)
    expect(out.length).toBeGreaterThan(40)
    expect(fails, JSON.stringify(fails, null, 1).slice(0, 4000)).toEqual([])
    expect(errs).toEqual([])
})

test('the home and the project switcher leave the page clean', async ({ page }) => {
    const errs = watch(page)
    await page.goto('?demo=1')
    await load(page)
    const out = await run(page, 'HOMERUN')
    const fails = out.filter((s) => !s.ok)
    expect(fails, JSON.stringify(fails, null, 1).slice(0, 3000)).toEqual([])
    expect(errs).toEqual([])
})
