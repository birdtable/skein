// The page in real mode, reading the stand-in contract under the /skein prefix, where every
// text a reader hands it is hostile: a message body, a name, a ticket, a link. Nothing it is
// handed runs, the policy refuses nothing the page itself needs, and the text is drawn as text.
import { expect, test, type Page } from '@playwright/test'
import { watch } from '../lib/checks.ts'

// the page has read the contract and drawn it: the header's static text says "running" before
const drawn = async (page: Page): Promise<void> => {
    await page.waitForFunction(() => !!(window as unknown as { __skein?: unknown }).__skein)
    await expect(page.locator('#sum1')).toHaveText(/\d+ running/)
}
const pwned = (page: Page): Promise<unknown> => page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)
const HOSTILE = 'img[src="x"], iframe, script:not([src]), [onerror], [onload], a[href^="javascript:"]'
async function injected(page: Page): Promise<string[]> {
    return page.evaluate((sel) => [...document.querySelectorAll(sel)].map((e) => e.outerHTML.slice(0, 80)), HOSTILE)
}
// Every hostile element or attribute the page adds from now on, kept even after a later step
// takes it away: what a step injected is caught whenever it lands, so no step waits for it.
async function record(page: Page): Promise<void> {
    await page.evaluate((sel) => {
        const seen: string[] = ((window as unknown as { __hostile: string[] }).__hostile = [])
        const look = (n: Node): void => {
            if (!(n instanceof Element)) return
            for (const e of [n, ...n.querySelectorAll(sel)]) if (e.matches(sel)) seen.push(e.outerHTML.slice(0, 80))
        }
        new MutationObserver((rs) => {
            for (const r of rs) {
                if (r.type === 'attributes') look(r.target)
                else r.addedNodes.forEach(look)
            }
        }).observe(document.documentElement, { subtree: true, childList: true, attributes: true, attributeFilter: ['onerror', 'onload', 'href', 'src'] })
    }, HOSTILE)
}
// two frames: what a step drew on the next frame is on the page before the next step
const frames = (page: Page): Promise<unknown> => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
const recorded = (page: Page): Promise<string[]> => page.evaluate(() => (window as unknown as { __hostile: string[] }).__hostile)

test('hostile text from the contract is drawn as text and runs nothing', async ({ page }) => {
    const errs = watch(page)
    const violations: string[] = []
    await page.exposeFunction('__csp', (v: string) => violations.push(v))
    await page.addInitScript(() => addEventListener('securitypolicyviolation', (e) => (window as unknown as { __csp(v: string): void }).__csp(e.violatedDirective + ' ' + e.blockedURI)))
    await page.goto('p/acme/')
    await drawn(page)
    await record(page)
    const S = (fn: string): Promise<unknown> => page.evaluate(fn)
    for (const step of [
        `__skein.setView('graph')`, `__skein.select('hub', true)`, `document.querySelector('[data-tab="bg"]').click()`, `document.querySelector('[data-tab="res"]').click()`,
        `document.querySelector('[data-tab="messages"]').click()`, `__skein.openChat({})`, `document.querySelector('#panel [data-conv]')?.click()`,
        `__skein.openChat({ sub: 'heat' })`, `__skein.setView('list')`, `__skein.toOverview()`, `__skein.pop('acct')`, `__skein.closePop()`, `__skein.pop('proj')`,
    ]) {
        await S(step)
        await frames(page)
        expect(await injected(page), step).toEqual([])
        expect(await pwned(page), step).toBeUndefined()
    }
    // what the last steps asked for has time to land, and nothing any step added was hostile
    await page.waitForTimeout(250)
    expect(await recorded(page)).toEqual([])
    expect(await pwned(page)).toBeUndefined()
    // drawn as text: the message body is there, as its characters
    await S(`__skein.openChat({ key: 'p:hub~shop-lead' })`)
    await expect(page.locator('#panel .btx').first()).toContainText('<img src=x onerror=')
    await page.goto('./')
    await page.waitForTimeout(800)
    expect(await injected(page)).toEqual([])
    expect(await pwned(page)).toBeUndefined()
    expect(violations).toEqual([])
    expect(errs.filter((e) => !/the stand-in has no/.test(e))).toEqual([])
})

test('the page is served with the strict policy, under the prefix, with relative URLs only', async ({ page, request }) => {
    const r = await request.get('p/acme/')
    expect(r.headers()['content-security-policy']).toContain("script-src 'self'")
    expect(r.headers()['content-security-policy']).not.toContain('unsafe-inline')
    const body = await r.text()
    expect(body).not.toMatch(/\b(?:src|href)="\/(?!\/)/)
    expect(body).toContain('name="skein-root" content="../../"')
    const redirect = await request.get('p/acme', { maxRedirects: 0 })
    expect(redirect.headers()['location']).toBe('acme/')
    await page.goto('p/acme/')
    await drawn(page)
})

test('a change on the stream reads the snapshot again, and a dropped stream reconnects', async ({ page, request }) => {
    const stats = async (): Promise<Record<string, number>> => (await request.get('_stand-in/stats')).json()
    const before = await stats()
    await page.goto('p/acme/')
    await drawn(page)
    // the stand-in sends one change 300 ms after the stream opens, then ends it
    await expect.poll(async () => (await stats())['snapshot']! - before['snapshot']!, { timeout: 8000 }).toBeGreaterThanOrEqual(2)
    await expect.poll(async () => (await stats())['events']! - before['events']!, { timeout: 12000 }).toBeGreaterThanOrEqual(2)
    await expect(page.locator('#livelbl')).toHaveText(/live|reconnecting/)
})

test('a value nobody read is the dash with "unread", never 0', async ({ page }) => {
    await page.goto('p/acme/')
    await drawn(page)
    // shop-lead's transcript was not read: its tokens are the dash, never 0
    await page.evaluate(`__skein.select('shop-lead', false)`)
    await page.evaluate(`document.querySelector('[data-tab="tokens"]').click()`)
    await expect(page.locator('#panel .ur[title^="unread"]').first()).toBeVisible()
    const text = await page.locator('body').innerText()
    expect(text).not.toMatch(/\b(NaN|undefined|null)\b/)
})
