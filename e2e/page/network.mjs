// What the page asks the network for (#2154, rule 7: the page has no reader of its own). Every
// browser context page-tests opens is watched, and each request the page makes is held to one
// list. In real mode: the page's own assets (/_astro/, /skein.svg and its PNG icons), the pages themselves, and
// the view's contract, its routes as the Go side writes them: internal/app/query/shape's
// testdata/golden/routes.json, which make goldens writes from api.go and goldens-check holds.
// So the list moves with the contract and asks for nothing the server does not serve. In demo
// mode (?demo=1) the page draws its example data and asks /api for nothing at all.
//
//   const net = network(); const b = net.watch(browser); ...jobs on b...; findings.push(...net.verdict())

import { readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..')

const ROUTES = 'internal/app/query/shape/testdata/golden/routes.json'

// the contract's routes as patterns: each {name} one path segment, nothing after but a query
export function contract(src = readFileSync(join(ROOT, ROUTES), 'utf8')) {
    const routes = JSON.parse(src).map((r) => r.path)
    if (!routes.length || routes.some((r) => typeof r !== 'string' || !r.startsWith('/')))
        throw new Error(`${ROUTES} names no route, or one that is not a path`)
    return routes.map(
        (r) =>
            new RegExp(
                '^' + r.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{\w+\}/g, '[^/]+') + '$',
            ),
    )
}

const ASSETS = [
    /^\/_astro\/[^/]+$/,
    /^\/skein\.svg$/,
    /^\/favicon-(16|32|48)\.png$/,
    /^\/apple-touch-icon\.png$/,
]

// why a request at url is refused in that mode, or '' when it is allowed
export function refused(url, demo, routes = contract()) {
    const u = new URL(url)
    if (u.protocol === 'data:' || u.protocol === 'blob:' || u.href === 'about:blank') return ''
    if (!/^https?:$/.test(u.protocol) || !['127.0.0.1', 'localhost'].includes(u.hostname))
        return 'it leaves the loopback view'
    const path = u.pathname
    if (demo && (path === '/api' || path.startsWith('/api/')))
        return 'demo mode asks /api for nothing'
    if (ASSETS.some((a) => a.test(path)) || routes.some((r) => r.test(path))) return ''
    return 'it is neither an asset of the page nor a route of the contract'
}

export function network() {
    const routes = contract()
    const bad = new Map()
    const seen = { real: 0, api: 0, demo: 0 }
    const note = (req) => {
        let frame = ''
        try {
            frame = req.isNavigationRequest() ? req.url() : req.frame().url()
        } catch {
            frame = req.url()
        }
        const demo = /[?&]demo=1(&|$)/.test(frame)
        const u = new URL(req.url())
        const why = refused(req.url(), demo, routes)
        seen[demo ? 'demo' : 'real']++
        if (!demo && u.pathname.startsWith('/api/')) seen.api++
        if (why)
            bad.set(
                `${req.method()} ${u.pathname}${u.search} in ${demo ? 'demo' : 'real'} mode`,
                why,
            )
    }
    return {
        // the browser, its every new context watched from its first request
        watch: (browser) =>
            new Proxy(browser, {
                get(b, k) {
                    if (k !== 'newContext') return typeof b[k] === 'function' ? b[k].bind(b) : b[k]
                    return async (...a) => {
                        const ctx = await b.newContext(...a)
                        ctx.on('request', note)
                        return ctx
                    }
                },
            }),
        verdict() {
            const out = [...bad].map(([r, why]) => `network: the page asked for ${r}, and ${why}`)
            if (!seen.api)
                out.push(
                    'network: no real-mode page asked the contract for anything, so this checked nothing',
                )
            if (!seen.demo)
                out.push('network: no demo page made a request, so this checked nothing')
            return out
        },
    }
}

// the list's own case: what a planted reader or a demo that reads the server would ask for is
// refused, and what the page asks for today is not
export function networkControl() {
    const at = 'http://127.0.0.1:1/'
    const cases = [
        ['api/state', false, true],
        ['api/v1/projects', true, true],
        ['api/projects', true, true],
        ['debug/vars', false, true],
        ['api/projects', false, true],
        ['api/v1/projects', false, false],
        ['api/v1/p/acme/agents/hub?from=1', false, false],
        ['api/v1/p/acme/snapshot', false, false],
        ['healthz', false, false],
        ['_astro/x.js', true, false],
        ['p/acme/?demo=1', true, false],
    ]
    const out = []
    for (const [p, demo, want] of cases)
        if (!!refused(at + p, demo) !== want)
            out.push(
                `network: its control ${want ? 'passes' : 'refuses'} /${p} in ${demo ? 'demo' : 'real'} mode`,
            )
    if (!refused('https://example.com/x.js', false))
        out.push('network: its control passes another host')
    return out
}
