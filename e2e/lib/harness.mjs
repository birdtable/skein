// The approved design's own checker (site/test/reference/harness.html) as a script to run in
// a page: in the page itself rather than around it in a frame, its waits on the page's
// frozen clock (window.__advance), and a call to window.__shot after each step. make parity
// photographs there; make check's page tests only count the steps, and judge the checks.

import fs from 'node:fs'

export const T0 = Date.parse('2026-10-21T13:04:00')

// Pauses a page's clock at T0 + 1 s, before it loads. An installed clock runs on real time until
// it is paused, and a pause at a moment already behind it throws, so the clock is installed a
// minute early: a loaded box may take that long between the two calls and the pause still lands
// on the same moment (#232). gap stands for that slow box, in make page-tests' own check of it.
export async function pause(page, gap = 0) {
    await page.clock.install({ time: T0 + 1000 - 60_000 })
    if (gap) await new Promise((r) => setTimeout(r, gap))
    await page.clock.pauseAt(T0 + 1000)
}

export const harness = (() => {
    const html = fs.readFileSync(
        new URL('../../site/test/reference/harness.html', import.meta.url),
        'utf8',
    )
    const js = html.slice(html.indexOf('<script>') + 8, html.lastIndexOf('</script>'))
    return (
        'window.F = window; window.ERR = [];' +
        js
            .split('\n')
            .filter((l) => !/^const q=|^const f=|^f\.|^if\(q\.get|^window\.sleep=/.test(l))
            .join('\n')
            .replace(
                /const step=async\(name,fn,wait=450\)=>\{([^]*?)await sleep\(wait\);/,
                (m, a) =>
                    `const step=async(name,fn,wait=450)=>{${a}await sleep(wait); await window.__shot(name);`,
            ) +
        '\nwindow.sleep = (ms) => window.__advance(ms);'
    )
})()

/** The same random numbers on every side: mulberry32, seeded. For addInitScript. */
export function seeded() {
    let t = 20261021
    Math.random = () => {
        t = (t + 0x6d2b79f5) >>> 0
        let r = Math.imul(t ^ (t >>> 15), 1 | t)
        r = (r + Math.imul(r ^ (r >>> 7), 61 | r)) ^ r
        return ((r ^ (r >>> 14)) >>> 0) / 4294967296
    }
}
