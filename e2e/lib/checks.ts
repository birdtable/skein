// The approved design's own checker (site/test/reference/harness.html), run in the page under
// test rather than in a frame around it: chk() and its matrix run() and HOMERUN(), as they
// are, but that they read this window. What a journey reads back from it.
import { readFileSync } from 'node:fs'
import type { Page } from '@playwright/test'

const HTML = readFileSync(new URL('../../site/test/reference/harness.html', import.meta.url), 'utf8')
const JS = HTML.slice(HTML.indexOf('<script>') + 8, HTML.lastIndexOf('</script>'))
/** The checker, in the page itself: F is this window, and the frame's loading lines are gone. */
export const HARNESS =
    'window.F = window; window.ERR = []; addEventListener("error", (e) => ERR.push(String(e.message))); addEventListener("securitypolicyviolation", (e) => ERR.push("CSP refused " + e.violatedDirective));' +
    JS.split('\n')
        .filter((l) => !/^const q=|^const f=|^f\.|^if\(q\.get/.test(l))
        .join('\n')

export interface Step {
    name: string
    ok: boolean
    min?: Record<string, number | null>
    [k: string]: unknown
}

/** Every page error and every policy refusal, from the first byte. */
export function watch(page: Page): string[] {
    const errs: string[] = []
    page.on('pageerror', (e) => errs.push('pageerror: ' + e.message))
    page.on('console', (m) => {
        if (m.type() === 'error') errs.push('console: ' + m.text())
    })
    return errs
}
/** How much faster than the real clock a page's CSS transitions and animations run, where
 *  the engine can be told (Chromium, through its DevTools protocol), and 1 where it can't. */
const FAST = 10
/** The real time a checker wait gives the CSS transitions, at most, at their normal rate. */
const SETTLE_MS = 350
/** The real time a checker wait gives the page's animations to finish, at most. */
const FINISH_MS = 2000
const rates = new WeakMap<Page, number>()

/** Freezes the page's clock before it loads: the checker's waits then move it, and nothing
 *  else does, so a live tick lands at the same step on every run (as make parity has it). A
 *  wait also lets the CSS transitions, which run on the real clock, settle: up to 350 ms of
 *  real time, a tenth of that where load() has them running ten times faster, and then until
 *  those still running have finished (settled). */
export async function freeze(page: Page): Promise<void> {
    const t0 = Date.parse('2026-10-21T13:04:00')
    // installed a minute early, so a slow box can't leave the pause behind the clock (#232, as
    // lib/harness.mjs's pause)
    await page.clock.install({ time: t0 + 1000 - 60_000 })
    await page.clock.pauseAt(t0 + 1000)
    await page.exposeFunction('__advance', async (ms: number) => {
        await page.clock.runFor(Math.round(ms))
        await new Promise((r) => setTimeout(r, Math.min(ms, SETTLE_MS) / (rates.get(page) ?? 1)))
        await settled(page)
    })
}
/** Waits for the page's finite animations and transitions to finish: a loaded machine draws
 *  late, and the checker would measure a panel still moving. The cap is Node's timer, since the
 *  page's own is frozen. */
async function settled(page: Page): Promise<void> {
    let cap: NodeJS.Timeout | undefined
    const done = page.evaluate(async () => {
        const moving = document.getAnimations().filter((a) => a.playState === 'running' && a.effect?.getComputedTiming().iterations !== Infinity)
        await Promise.all(moving.map((a) => a.finished.catch(() => {})))
    })
    await Promise.race([done, new Promise<void>((r) => (cap = setTimeout(r, FINISH_MS)))])
    clearTimeout(cap)
}
/** Runs the page's CSS transitions and animations FAST times faster, where the engine can be
 *  told: every one that settled in a wait at the normal rate settles in its share of the wait,
 *  so the matrix's real waits shrink by as much (#3844). WebKit can't be told, and keeps the rate. */
async function hasten(page: Page): Promise<void> {
    if (page.context().browser()?.browserType().name() !== 'chromium') return
    const cdp = await page.context().newCDPSession(page)
    await cdp.send('Animation.enable')
    await cdp.send('Animation.setPlaybackRate', { playbackRate: FAST })
    rates.set(page, FAST)
}
/** Waits for the page to have drawn, then loads the checker into it. */
export async function load(page: Page, frozen = false): Promise<void> {
    await page.waitForFunction(() => !!(window as unknown as { __skein?: unknown }).__skein)
    await page.evaluate(() => document.fonts.ready)
    if (!frozen) await page.waitForTimeout(600)
    else await hasten(page)
    await page.evaluate(HARNESS + (frozen ? '\nwindow.sleep = (ms) => window.__advance(ms);' : ''))
}
export const run = (page: Page, fn: 'run' | 'HOMERUN'): Promise<Step[]> => page.evaluate(`window.${fn}()`) as Promise<Step[]>
