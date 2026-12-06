// axe-core in the page-tests: Playwright evaluates axe's source in the page from
// outside it, so the page's policy stays as it is, and the violations of WCAG 2.2 AA are counted
// per state and rule against page/axe-baseline.json. A count may only go down: a higher
// one, or a rule new to a state, fails and names the node (an unlabelled button is
// `button-name: button#go`); a lower one that was not written down fails with the command that
// writes it. The harness's own contrast, target, keyboard and font-floor checks stay as they are.
//
//   node page/run.mjs --lower-axe    writes the baseline where counts went down, never up
//   node page/run.mjs --grow-axe     writes it as found, for a person who means to let it grow

import fs from 'node:fs'

const source = fs.readFileSync(new URL('../node_modules/axe-core/axe.min.js', import.meta.url), 'utf8')
export const BASELINE = new URL('../page/axe-baseline.json', import.meta.url)
// WCAG 2.2 AA and the levels under it (axe 4.10 tags no 2.2-only A rule beyond target-size)
export const TAGS = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']

// found: state -> rule -> [node, ...], filled by every scan in the run
export const found = {}

// the node as a reader finds it: its tag, id and first classes, and its text if a button or link
const name = (n) => n.target.join(' ').slice(0, 120)

// axe waits on timers, and a page with a paused clock never fires them: while it runs, the
// clock is moved on in small steps, so scan comes after a page's other checks, never before.
export async function scan(page, state) {
    await page.evaluate(source)
    let done = false
    const run = page
        .evaluate((tags) => window.axe.run(document, { runOnly: { type: 'tag', values: tags }, resultTypes: ['violations'] }), TAGS)
        .finally(() => (done = true))
    while (!done) {
        await Promise.race([run.catch(() => {}), new Promise((r) => setTimeout(r, 50))])
        if (!done) await page.clock.runFor(50).catch(() => {})
    }
    const res = await run
    const by = (found[state] ??= {})
    for (const v of res.violations) (by[v.id] ??= []).push(...v.nodes.map(name))
}

// verdict is the ratchet's verdict on what a run found against a baseline, as findings
export function verdict(found, base) {
    const out = []
    for (const [state, rules] of Object.entries(found)) {
        for (const [rule, nodes] of Object.entries(rules)) {
            const was = base[state]?.[rule] ?? 0
            if (nodes.length > was) out.push(`axe ${state}: ${rule} on ${nodes.length}, baseline ${was}: ${[...new Set(nodes)].slice(0, 3).join(' | ')}`)
        }
        for (const [rule, was] of Object.entries(base[state] ?? {})) {
            const now = rules[rule]?.length ?? 0
            if (now < was) out.push(`axe ${state}: ${rule} on ${now}, baseline ${was}; lower it with: node page/run.mjs --lower-axe`)
        }
    }
    return out
}

// judge is the verdict on this run's scans, and with a flag the baseline written again
export function judge(argv) {
    const base = JSON.parse(fs.readFileSync(BASELINE, 'utf8'))
    const out = verdict(found, base)
    const next = {}
    const grow = argv.includes('--grow-axe'),
        lower = argv.includes('--lower-axe')
    if (grow || lower) {
        for (const [state, rules] of Object.entries(found)) {
            for (const [rule, nodes] of Object.entries(rules)) {
                const was = base[state]?.[rule]
                const n = grow || was === undefined ? nodes.length : Math.min(was, nodes.length)
                if (grow || was !== undefined) (next[state] ??= {})[rule] = n
            }
        }
        // states this run did not reach keep their rows
        for (const [state, rules] of Object.entries(base)) if (!found[state]) next[state] = rules
        for (const [state, rules] of Object.entries(next)) for (const r of Object.keys(rules)) if (!rules[r]) delete rules[r]
        const sorted = Object.fromEntries(Object.keys(next).sort().map((k) => [k, Object.fromEntries(Object.entries(next[k]).sort())]))
        fs.writeFileSync(BASELINE, JSON.stringify(sorted, null, 2) + '\n')
        return lower ? out.filter((f) => !f.includes('lower it with')) : []
    }
    return out
}
