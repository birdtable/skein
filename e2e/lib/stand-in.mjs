// The journeys' stand-ins: the skein binary built from
// this tree, `skein engine web` (Skein Web) on loopback, and in front of it what tailscale serve --set-path
// /skein does, a proxy that takes the prefix off. Under /skein/api/ the proxy answers itself,
// with the contract's golden shapes carrying hostile text, so the page's escaping, its
// policy and its re-reads are driven through the real binary's page. Nothing of the
// machine's is read: the roster is the made-up acme's, and the binary keeps its state, the
// index and the ledger, in a folder of its own, gone when the stand-in stops.
//
//   node lib/stand-in.mjs <port>     the proxy on <port>, the binary on a free port of its own

import { readFileSync, rmSync } from 'node:fs'
import { createServer, request } from 'node:http'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv } from './clean-env.mjs'
import { fakeClaude } from './fake-claude.mjs'
import { onFreePort, serve } from './free-port.mjs'
import { closeDown, makeState, sweepStale } from './state-dir.mjs'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..')
const GATE = +(process.argv[2] || 7471)
sweepStale()
const STATE = makeState()
process.on('exit', () => rmSync(STATE, { recursive: true, force: true }))
const golden = (n) => JSON.parse(readFileSync(join(ROOT, 'internal/app/query/shape/testdata', n + '.json'), 'utf8'))

// What a transcript, a roster or a reader could hand the page that would run if it were
// drawn as markup. Each sets window.__pwned; the journey says it never is.
export const HOSTILE = [
    '<img src=x onerror="window.__pwned=1">',
    '"><svg onload="window.__pwned=2"><b x="',
    "'><script>window.__pwned=3</script>",
    '</textarea><iframe src="javascript:window.__pwned=4"></iframe>',
]
const H = (i) => HOSTILE[i % HOSTILE.length]

function hostile() {
    const snap = golden('snapshot')
    const now = new Date()
    const iso = (ms) => new Date(now.getTime() - ms).toISOString()
    snap.at = now.toISOString()
    snap.agents.forEach((a, i) => {
        a.why = H(i) + ' why'
        if (a.doing) a.doing.target = H(i + 1)
        if (a.assignment) a.assignment.ticket = H(i + 2)
        a.responsibility = i % 2 ? null : H(i + 3)
        a.annotate = [H(i) + ' rate limit']
        if (a.open) a.open.claude = 'javascript:window.__pwned=5'
        if (a.since) a.since = iso(5 * 60000)
    })
    snap.outside = [{ label: H(1), state: 'idle' }]
    snap.needsYou.forEach((n, i) => (n.what = H(i)))
    snap.events = [{ at: iso(60000), agent: 'hub', kind: 'sideways', what: H(0), source: 'hook' }]
    snap.mcp.forEach((m) => {
        m.server = H(2)
        m.tools.forEach((t) => (t.tool = H(3)))
    })
    snap.unread = [{ what: H(0), source: 'git', why: H(1) }]
    const act = golden('activity')
    act.from = iso(3600000)
    act.to = now.toISOString()
    act.messages = [
        { at: iso(50 * 60000), from: 'hub', to: 'shop-lead', text: H(0) + ' ' + 'x'.repeat(200), provenance: 'both', delivered: true, sideways: false, outside: false, cost: 1200 },
        { at: iso(20 * 60000), from: H(1), to: 'hub', text: H(2), provenance: 'received', delivered: null, sideways: false, outside: true, cost: null },
        { at: iso(5 * 60000), from: 'builder-2', to: 'hub', text: H(3), provenance: 'sent', delivered: null, sideways: true, outside: false, cost: null },
        { at: iso(2 * 60000), from: 'shop-lead', to: 'builder-2', text: null, provenance: 'both', delivered: true, sideways: false, outside: false, cost: 800 },
    ]
    const detail = golden('agent')
    detail.agent = snap.agents[0]
    detail.steps.forEach((s, i) => (s.target = H(i)))
    detail.lifecycle.forEach((e, i) => (e.what = H(i)))
    detail.leftOff = { text: H(2), at: iso(3600000), source: 'git' }
    detail.messages = act.messages
    detail.background.forEach((b, i) => (b.what = H(i)))
    detail.process.forEach((p, i) => (p.name = H(i)))
    const hist = golden('history')
    hist.events.forEach((e, i) => (e.what = H(i)))
    const home = golden('home')
    home.projects.forEach((p, i) => (p.accounts = [H(i)]))
    home.needsYou.forEach((n, i) => (n.what = H(i)))
    home.accounts.forEach((a, i) => (a.name = H(i)))
    const registry = golden('registry')
    registry.projects.forEach((p, i) => (p.name = H(i)))
    // the registry's first read names the accounts the answer then fills, as on a machine
    registry.machine.accounts = home.accounts.map((a) => a.name)
    const cap = golden('capacity')
    cap.profiles = [cap.profile.name, H(0)]
    // the timeline and the samples: the agents of the snapshot, over a day, with hostile reasons
    const timeline = golden('timeline')
    timeline.from = iso(24 * 3600000)
    timeline.to = now.toISOString()
    timeline.agents = snap.agents.map((a, i) => ({ agent: a, states: [{ at: iso(6 * 3600000), state: a.state, why: H(i) }], context: [] }))
    timeline.events = [{ at: iso(3600000), agent: 'hub', kind: 'compact', what: H(1), source: 'transcript' }]
    timeline.pauses = [{ from: iso(5 * 3600000), to: iso(4 * 3600000), what: H(2) }]
    timeline.gaps = []
    const samples = golden('samples')
    samples.agents.forEach((a) => a.samples.forEach((x) => (x.tree ?? []).forEach((p, i) => (p.name = H(i)))))
    return { snap, act, detail, hist, home, registry, cap, rel: golden('relations'), timeline, samples }
}

const stats = { snapshot: 0, activity: 0, history: 0, agent: 0, events: 0, home: 0, registry: 0, timeline: 0, samples: 0 }
function api(path, res) {
    const f = hostile()
    const json = (v) => {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify(v))
    }
    if (path === '/api/v1/events') {
        // one change, then the stream ends: the page reads again, and reconnects after its backoff
        stats.events++
        res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' })
        res.write(': open\n\n')
        setTimeout(() => {
            res.write(`event: change\ndata: ${JSON.stringify({ project: 'acme', at: new Date().toISOString(), what: 'snapshot' })}\n\n`)
            setTimeout(() => res.end(), 200)
        }, 300)
        return
    }
    if (path === '/api/v1/projects') return stats.home++, json(f.home)
    if (path === '/api/v1/registry') return stats.registry++, json(f.registry)
    if (path === '/api/v1/capacity') return json(f.cap)
    const m = /^\/api\/v1\/p\/([^/]+)\/(snapshot|activity|history|relations|timeline|samples|agents\/.+)$/.exec(path)
    if (!m) {
        res.writeHead(404, { 'Content-Type': 'text/plain' })
        return res.end('the stand-in has no ' + path)
    }
    const kind = m[2].split('/')[0]
    if (kind === 'agents') return stats.agent++, json(f.detail)
    stats[kind] = (stats[kind] ?? 0) + 1
    return json({ snapshot: f.snap, activity: f.act, history: f.hist, relations: f.rel, timeline: f.timeline, samples: f.samples }[kind])
}

// the view on a port of its own, picked again when it could not have it
const { port: VIEW, child: bin, startMs, budget } = await onFreePort((port) =>
    serve(join(ROOT, 'skein'), ['engine', 'web', '--file', join(ROOT, 'internal/formation/testdata/acme.toml'), '--addr', `127.0.0.1:${port}`], {
        // never the machine's claude, its home or its state: the tests' stand-in, fixture home
        // and a state folder of the stand-in's own, so the machine's index is never opened
        env: {
            ...cleanEnv(),
            SKEIN_CLAUDE: fakeClaude(),
            CLAUDE_CONFIG_DIR: join(ROOT, 'internal/view/read/testdata/claude'),
            XDG_STATE_HOME: STATE,
        },
        up: /serving the view on/,
        check: async () => (await fetch(`http://127.0.0.1:${port}/healthz`)).ok,
    }),
).catch((e) => {
    console.error(`skein engine web did not come up: is ./skein built with its page? make build\n${e.message}`)
    process.exit(1)
})
let ending = false
bin.on('exit', (c) => {
    if (ending) return
    console.error(`skein engine web exited (${c})`)
    process.exit(1)
})
// the folder goes after the binary has closed its index, not before it
for (const s of ['SIGINT', 'SIGTERM'])
    process.on(s, () => {
        ending = true
        closeDown(bin, STATE).finally(() => process.exit(0))
    })

// how close the start came to its budget, measured
console.log(`stand-in: skein engine web up in ${(startMs / 1000).toFixed(1)} s of ${budget.why}`)

createServer((req, res) => {
    const url = new URL(req.url, 'http://x')
    if (url.pathname === '/skein/_stand-in/stats') {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        return res.end(JSON.stringify(stats))
    }
    if (url.pathname.startsWith('/skein/api/')) return api(url.pathname.slice('/skein'.length), res)
    // what tailscale serve --set-path /skein does: the prefix off, the rest as it came
    const path = url.pathname.startsWith('/skein/') ? url.pathname.slice('/skein'.length) + url.search : req.url
    const up = request({ host: '127.0.0.1', port: VIEW, path, method: req.method, headers: req.headers }, (r) => {
        res.writeHead(r.statusCode, r.headers)
        r.pipe(res)
    })
    up.on('error', (e) => {
        res.writeHead(502)
        res.end(String(e))
    })
    req.pipe(up)
}).listen(GATE, '127.0.0.1', () => console.log(`stand-in: skein engine web on ${VIEW}, the /skein prefix on ${GATE}`))
