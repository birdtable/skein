// A made-up machine for the binary to read in real mode, as internal/tooling/acceptance's fixtures
// have it: Claude's folder of the acme fleet, the account switcher's files and machine.toml
// from the readers' testdata, in state and config folders under a home of the run's own. With
// `empty`, a first run: the registry holds no project and there is no machine.toml. With
// `cswap-unread`, the fleet with the switcher's usage file cut off mid-write, and with
// `cswap-past`, every account past its line and acme's builder-2 queued on its limit (v48).
// With `outside`, the fleet and four sessions outside acme's roster, one in each state the
// view serves (outside.mjs).
// Nothing of the machine running it is read but its process table
// and its memory, which the readers mark unread where they cannot say.
//
//   const m = await machine('fleet' | 'empty' | 'cswap-unread' | 'cswap-past' | 'outside', port, env?); ...; m.stop()

import { execFile, spawn } from 'node:child_process'
import fs from 'node:fs'
import http from 'node:http'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { promisify } from 'node:util'
import { cleanEnv } from '../lib/clean-env.mjs'
import { fakeClaude } from '../lib/fake-claude.mjs'
import { outsideMachine } from './outside.mjs'

const ROOT = path.resolve(new URL('../..', import.meta.url).pathname)
const DATA = path.join(ROOT, 'internal/view/read/testdata')

// free is a port nothing on this machine listens on now. A fixed port is shared with every
// other checkout's make check, and a view already answering there is used, not started, so
// the run read another checkout's binary until that one stopped.
const free = () =>
    new Promise((resolve, reject) => {
        const s = net.createServer()
        s.on('error', reject)
        s.listen(0, '127.0.0.1', () => {
            const { port } = s.address()
            s.close(() => resolve(port))
        })
    })

export async function machine(kind, port, extra = {}) {
    if (!port) port = await free()
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'skein-real-'))
    const state = path.join(tmp, 'state'),
        config = path.join(tmp, '.config')
    fs.mkdirSync(path.join(state, 'skein'), { recursive: true })
    fs.mkdirSync(path.join(config, 'skein'), { recursive: true })
    const out = kind === 'outside' ? outsideMachine(tmp, tmp) : null
    if (kind !== 'empty') fs.copyFileSync(path.join(DATA, 'machine.toml'), path.join(config, 'skein', 'machine.toml'))
    const lines = []
    const cswap = kind.startsWith('cswap-') ? switcher(tmp, kind, lines) : path.join(ROOT, 'internal/adapters/account/cswap/testdata/cswap')
    const env = {
        ...cleanEnv(),
        HOME: tmp,
        CLAUDE_CONFIG_DIR: out ? out.claude : path.join(DATA, 'claude'),
        SKEIN_CSWAP_DIR: cswap,
        XDG_STATE_HOME: state,
        XDG_CONFIG_HOME: config,
        SKEIN_PROJECT: '',
        // Never the machine's claude: the tests' stand-in, which starts nothing and prints
        // the fixture (FAKE_CLAUDE_MODE=slow makes it the slow endpoint).
        SKEIN_CLAUDE: fakeClaude(),
        ...extra,
    }
    // the registry is rows of the machine's database, so the Engine runs first and the binary
    // registers each project through it, as a person does
    const ledger = await engine(tmp, env, lines)
    const roster = kind === 'empty' ? [] : [...['acme', 'tidy'].map((p) => [p, path.join(DATA, p, 'skein.toml')]), ...(out ? out.projects : [])]
    try {
        for (const [name, file] of roster)
            await promisify(execFile)(path.join(ROOT, 'skein'), ['projects', 'add', name, file, '--apply'], { cwd: tmp, env })
    } catch (e) {
        ledger.stop()
        throw e
    }
    const bin = spawn(path.join(ROOT, 'skein'), ['engine', 'web', '--all', '--addr', `127.0.0.1:${port}`], {
        cwd: tmp,
        env,
        stdio: ['ignore', 'pipe', 'pipe'],
    })
    let said = '' // what engine web says, to tell a port another holds from its own page
    bin.stdout.on('data', (d) => (said += d))
    bin.stderr.on('data', (d) => ((said += d), process.stderr.write(d)))
    const url = `http://127.0.0.1:${port}/`
    for (let i = 0; i < 50; i++) {
        try {
            if ((await fetch(url + 'healthz')).ok) break
        } catch {
            /* not up yet */
        }
        await new Promise((r) => setTimeout(r, 200))
    }
    // engine web that finds another on its port says so and waits behind it: never read that one
    await new Promise((r) => setTimeout(r, 300))
    if (said.includes('answers already')) {
        bin.kill()
        throw new Error(`skein engine web did not serve ${url}: something else holds the port`)
    }
    if (bin.exitCode !== null)
        throw new Error(`skein engine web did not serve ${url}: it exited ${bin.exitCode}`)
    return {
        url,
        home: tmp,
        stop: () => (bin.kill(), ledger.stop(), out?.stop(), fs.rmSync(tmp, { recursive: true, force: true })),
    }
}

// The view reads the ledger from skein-engine, so a machine runs one on its own state folder, which
// holds its registry too, and sends it each ledger line there is. Its socket's folder is under /tmp,
// where a socket's path is short enough.
async function engine(tmp, env, lines) {
    const bin = path.join(tmp, 'skein-engine')
    fs.symlinkSync(path.join(ROOT, 'skein'), path.join(tmp, 'skein')) // the Engine's web worker is the skein beside it
    await promisify(execFile)('go', ['build', '-o', bin, './cmd/skein-engine'], { cwd: ROOT, maxBuffer: 16 << 20 })
    const run = fs.mkdtempSync('/tmp/skein-run-')
    const p = spawn(bin, [], { cwd: tmp, env: { ...env, XDG_RUNTIME_DIR: run }, stdio: ['ignore', 'ignore', 'inherit'] })
    // it owns no fleet, so it has no worker to end, and nothing of it outlasts the folder
    const stop = () => (p.kill('SIGKILL'), fs.rmSync(run, { recursive: true, force: true }))
    const record = path.join(env.XDG_STATE_HOME, 'skein', 'engine', 'socket')
    const call = (method, route, body) =>
        new Promise((resolve, reject) => {
            const socketPath = fs.readFileSync(record, 'utf8').trim()
            const req = http.request({ socketPath, method, path: route }, (res) => {
                let text = ''
                res.on('data', (d) => (text += d))
                res.on('end', () => (res.statusCode === 200 ? resolve(text) : reject(new Error(`${route}: ${res.statusCode}`))))
            })
            req.on('error', reject)
            req.end(body)
        })
    // every message carries the door's number, which /up answers with
    let contract
    try {
        for (let i = 0; ; i++) {
            try {
                contract = JSON.parse(await call('GET', '/up')).contract
                break
            } catch (e) {
                if (i === 150 || p.exitCode !== null) throw e
                await new Promise((r) => setTimeout(r, 200))
            }
        }
        for (const line of lines) await call('POST', '/ledger', JSON.stringify({ contract, project: line.project, line }))
    } catch (e) {
        stop()
        throw e
    }
    return { stop }
}

// the readers' switcher, copied, its usage file cut off or every account past the line
function switcher(tmp, kind, lines) {
    const dir = path.join(tmp, 'cswap')
    fs.cpSync(path.join(ROOT, 'internal/adapters/account/cswap/testdata/cswap'), dir, { recursive: true })
    const usage = path.join(dir, 'cache', 'usage.json')
    if (kind === 'cswap-unread') fs.writeFileSync(usage, fs.readFileSync(usage, 'utf8').slice(0, 200))
    else {
        const soon = (h) => new Date(Date.now() + h * 3600e3).toISOString()
        const row = (email, h5, wk, r5, scoped) => ({
            email,
            lastGood: { five_hour: { pct: h5, resets_at: soon(r5) }, seven_day: { pct: wk, resets_at: soon(90) }, scoped },
            fetchedAt: Date.now() / 1000,
        })
        // model-scoped weeks: work's first above its 5 hours and its shared week, its
        // second unread; team's under both, so it never names itself
        const opus = (pct) => ({ name: 'Opus', pct, resets_at: soon(50) })
        const accounts = {
            1: row('alex@example.com', 94, 40, 1, [opus(97.4), { name: 'Model B', pct: null }]),
            2: row('sam@example.com', 91, 52, 1.5, [opus(30)]),
            3: row('kim@example.com', 20, 96, 2),
        }
        fs.writeFileSync(usage, JSON.stringify({ schemaVersion: 2, accounts }))
        const at = new Date(Date.now() - 10 * 60e3).toISOString()
        // the guard's words, with work's reset in the machine's own clock
        const until = new Date(Date.now() + 1.5 * 3600e3).toTimeString().slice(0, 5)
        const reason = `limit, until ${until} today (5-hour window resets): work is at 91% of its 5-hour limit, and every account is at or above account_reserve, 95%`
        // this machine's name as skein spells it: the view reads its own chain and no other
        const here = os.hostname().split('.')[0].toLowerCase() || 'local'
        lines.push({ schema: 2, at, machine: here, project: 'acme', agent: 'builder-2', action: 'queued', reason })
    }
    return dir
}

if (process.argv[1] === new URL(import.meta.url).pathname) {
    const m = await machine(process.argv[2] || 'fleet', +(process.argv[3] || 7495))
    console.log(m.url)
    process.on('SIGTERM', () => (m.stop(), process.exit(0)))
    setInterval(() => {}, 1e6)
}
