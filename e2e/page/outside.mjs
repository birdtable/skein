// The made-up machine's sessions outside acme's roster, one in each state the view serves:
// tidy's reviewer idle, a session in no roster working, one that is gone, and
// a name two other rosters declare. acme's hub heard from each in the last hour. The two
// live ones are stand-in processes of this run's own, a sleep each, whose records carry
// their pid and start as the binary reads one, and the fake claude's list names them, so it
// reads them alive from the real process table; they end with the machine. Nothing of the
// machine's own sessions is read.
//
//   const o = outsideMachine(tmp, home); ... o.claude (CLAUDE_CONFIG_DIR), o.projects, o.stop()

import { execFileSync, spawn } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(new URL('../..', import.meta.url).pathname)
const DATA = path.join(ROOT, 'internal/view/read/testdata')
const HUB = '11111111-1111-4111-8111-111111111111'

// what the snapshot serves for each: its label, state, what it is and the folder it works
// in; each talked with acme's hub
export const SERVED = [
    { label: 'tidy · reviewer', state: 'idle', description: 'an agent of tidy', dir: '~/repos/tidy' },
    { label: 'scratch', state: 'working', description: 'a session in no roster', dir: '~/scratch' },
    { label: 'gone', state: 'unknown', description: 'a session in no roster', dir: null },
    { label: "builder: kit's or tidy's?", state: 'unknown', description: "kit's or tidy's builder, not known which", dir: null },
].map((o) => ({ ...o, talked: 'hub' }))

// What an outside session's panel says wrong, given its text and markup: it says its name,
// state, description, folder and whom it talked with, and nothing skein would do to it, since
// skein never started it. `talked` is optional, for a snapshot whose messages
// are older than the window; `unread` is a panel opened before any answer that holds its
// messages, which says so under the heading, never nothing.
const OFFERS = [
    [/undefined/, 'undefined'],
    [/skein \w+ "/, 'a skein command'],
    [/Copy start line|Open in Claude|Open in Superset/, 'a launcher action'],
    [/superset:\/\/|data-copy=|role="tab"/, 'a launcher action, a copy or a tab'],
]
export function panelSays(text, html, want) {
    const bad = []
    for (const s of [want.label, want.state, want.description, want.dir])
        if (s && !text.includes(s)) bad.push(`it does not say ${JSON.stringify(s)}`)
    // innerText is as drawn, and the heading is drawn in capitals
    if (!/Talked with/i.test(text)) bad.push('it has no Talked with, which reads as no one')
    if (want.unread && !/Talked with[^]*not read yet: open a fleet agent it talked with/i.test(text))
        bad.push('it does not say whom it talked with is not read yet')
    if (want.talked && !new RegExp(`Talked with[^]*\\b${want.talked}\\b`, 'i').test(text))
        bad.push(`it does not say it talked with ${want.talked}`)
    for (const [re, what] of OFFERS) {
        const m = text.match(re) || html.match(re)
        if (m) bad.push(`it offers ${what}: ${JSON.stringify(m[0])}`)
    }
    return bad
}

// a live stand-in: its pid and its start as the binary reads one (internal/proc): ps's
// lstart in UTC on macOS, and on Linux field 22 of /proc/<pid>/stat, the start in clock
// ticks, as Claude writes procStart there
function live() {
    const p = spawn('sleep', ['3600'], { stdio: 'ignore' })
    if (process.platform === 'linux') {
        const stat = fs.readFileSync(`/proc/${p.pid}/stat`, 'utf8')
        return { p, start: stat.slice(stat.lastIndexOf(')') + 1).trim().split(/\s+/)[19] }
    }
    const start = execFileSync('ps', ['-o', 'lstart=', '-p', String(p.pid)], {
        env: { ...process.env, LC_ALL: 'C', TZ: 'UTC' },
        encoding: 'utf8',
    }).trim()
    return { p, start }
}

export function outsideMachine(tmp, home) {
    const claude = path.join(tmp, 'claude')
    fs.cpSync(path.join(DATA, 'claude'), claude, { recursive: true })
    const now = Date.now()
    const procs = [],
        listed = []
    for (const [name, status, dir] of [
        ['reviewer', 'idle', path.join(home, 'repos', 'tidy')],
        ['scratch', 'busy', path.join(home, 'scratch')],
    ]) {
        const { p, start } = live()
        procs.push(p)
        const rec = {
            pid: p.pid,
            procStart: start,
            sessionId: `0000000${procs.length}-0000-4000-8000-00000000000${procs.length}`,
            cwd: dir,
            name,
            status,
            startedAt: now - 3600e3,
            statusUpdatedAt: now - 60e3,
            version: '2.1.304',
            kind: 'interactive',
        }
        fs.writeFileSync(path.join(claude, 'sessions', `${p.pid}.json`), JSON.stringify(rec, null, 2))
        const { pid, sessionId, cwd, kind, startedAt } = rec
        listed.push({ pid, sessionId, cwd, name, kind, status, startedAt })
    }
    // what the fake claude's agents --json prints: Claude's list leaves an ended session out
    fs.writeFileSync(path.join(claude, 'fake-agents.json'), JSON.stringify(listed))
    // hub heard from each of the four in the last hour
    const transcript = path.join(claude, 'projects', '-acme-home-agents-hub', `${HUB}.jsonl`)
    const lines = ['reviewer', 'scratch', 'gone', 'builder'].map((from, i) =>
        JSON.stringify({
            promptId: `a0000009-0000-4000-8000-00000000000${i}`,
            sessionId: HUB,
            cwd: '/acme-home/agents/hub',
            uuid: 'u',
            parentUuid: null,
            version: '2.1.304',
            isSidechain: false,
            type: 'user',
            timestamp: new Date(now - (40 - i * 5) * 60e3).toISOString(),
            message: { role: 'user', content: `<cross-session-message from="${from}">Done here.</cross-session-message>` },
        }),
    )
    fs.appendFileSync(transcript, lines.join('\n') + '\n')
    // a third roster that declares builder, as tidy does: which one it is is not known
    const kit = path.join(tmp, 'kit.toml')
    fs.writeFileSync(
        kit,
        'project  = "kit"\nskein    = "0.1"\nlauncher = "tmux"\ncap      = 1\nhome     = "/kit-home"\n\n' +
            '[[agent]]\nname     = "builder"\nrole     = "builder"\nrepo     = "kit/app"\nworktree = "builder"\n',
    )
    return {
        claude,
        projects: `\n[project.kit]\nfile = ${JSON.stringify(kit)}\nregistered = 2026-10-21T08:00:00Z\n`,
        stop: () => procs.forEach((p) => p.kill()),
    }
}
