// What the page draws on a server that answers the snapshot and each agent's own answer, but
// not yet /timeline, /activity or /samples, as the real view does today. Every field
// served is drawn, from the contract's own examples (test/contract, the golden files of
// internal/app/query/shape): the page once dropped an agent's messages, its MCP calls, its process
// reading, its branch and its unpushed work, its changed settings and the whole feed, while
// the answers held them.

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

import { mirror } from '../src/lib/mirror.ts'
import { setNow } from '../src/lib/time.ts'

const golden = (n) =>
    JSON.parse(readFileSync(new URL(`./contract/${n}.json`, import.meta.url), 'utf8'))
const snap = golden('snapshot')
const hub = golden('agent')
const now = Date.parse(snap.at)
setNow(now, () => now)

// the answers as the real server gives them: no timeline, no window, no samples
const answers = (over = {}) => ({
    project: 'acme',
    home: null,
    snap,
    timeline: null,
    msgs: null,
    win: null,
    samples: [],
    cap: null,
    nowMs: now,
    loadedAt: now,
    demo: false,
    ...over,
})
const agentIn = (w, id) => w.A.find((a) => a.id === id)

test("an agent's own answer brings its messages while the window's are not served", () => {
    const before = mirror(answers())
    assert.equal(before.MSG.length, 0, 'no message is made up before any answer has them')
    assert.equal(agentIn(before, 'hub').detail, undefined)
    const w = mirror(answers({ details: { hub } }))
    assert.deepEqual(
        w.MSG.map((m) => [m.f, m.to]),
        hub.messages.map((m) => [m.from, m.to]),
    )
    assert.ok(
        w.MSG.some((m) => m.out),
        'the message from outside the fleet is kept, its sender drawn as outside',
    )
    assert.equal(agentIn(w, 'hub').detail, true)
    // the same message read in two agents' answers is one message
    const lead = { ...hub, agent: { ...hub.agent, name: 'shop-lead' } }
    assert.equal(mirror(answers({ details: { hub, 'shop-lead': lead } })).MSG.length, 2)
})

test('a message between session ids is drawn between the agents the snapshot names', () => {
    const s = structuredClone(snap)
    const g = s.agents.find((a) => a.name === 'hub')
    g.session = 'a1b2c3d4e5f60718'
    const m = hub.messages.find((x) => x.from === 'hub')
    const d = { ...hub, messages: [{ ...m, from: 'a1b2c3d4e5f60718' }] }
    const w = mirror(answers({ snap: s, details: { hub: d } }))
    assert.deepEqual(
        w.MSG.map((x) => [x.f, x.to]),
        [['hub', m.to]],
    )
})

test("the snapshot's feed is drawn in the design's marks", () => {
    const s = structuredClone(snap)
    s.events.push(
        {
            at: snap.at,
            agent: 'hub',
            kind: 'compaction',
            what: 'the context was compacted',
            source: 'transcript',
        },
        {
            at: snap.at,
            agent: 'hub',
            kind: 'sideways',
            what: 'hub to builder-2',
            source: 'transcript',
        },
        {
            at: snap.at,
            agent: 'hub',
            kind: 'start',
            what: 'a session started',
            source: 'transcript',
        },
    )
    const ev = mirror(answers({ snap: s })).LIVEEV
    assert.deepEqual(
        ev.map((e) => [e.id, e.s, e.txt]),
        [
            ['scout-3f2a', 'starting', 'started by builder-2'],
            ['hub', 'compact', undefined],
            ['hub', 'sideways', 'hub to builder-2'],
            ['hub', 'starting', undefined],
        ],
    )
})

test("MCP calls are the agent's own answer's, and the project's are the snapshot's", () => {
    const w = mirror(answers({ details: { hub } }))
    assert.deepEqual(
        w.MCPWIN.hub?.map((x) => [x.name, x.n, x.err, x.tools.get_pull_request]),
        [['github', 41, 2, 30]],
    )
    assert.deepEqual(
        w.SNAPMCP.map((x) => [x.name, x.n]),
        [['github', 41]],
    )
})

test('the process table now: CPU and footprint, every process, rss never summed', () => {
    const MB = 1 << 20
    const a = agentIn(mirror(answers({ details: { hub } })), 'hub')
    assert.equal(a.nowRes.cpu, 3)
    assert.equal(a.nowRes.mem, hub.agent.usage.memMean / MB)
    assert.equal(a.nowRes.n, 2)
    assert.deepEqual(
        a.nowRes.procs.map((p) => [p.name, p.kind, p.mem, p.cpu]),
        [
            ['claude', 'claude', 545259520 / MB, 4.2],
            ['node', 'mcp', null, null],
        ],
    )
    // before its own answer is in, the snapshot's usage alone, with no count of processes
    const b = agentIn(mirror(answers()), 'hub')
    assert.equal(b.nowRes.cpu, 3)
    assert.equal(b.nowRes.n, null)
})

test('the worktree, its branch, its unsaved work and the changed settings are drawn', () => {
    const s = structuredClone(snap)
    const g = s.agents.find((a) => a.name === 'hub')
    g.git = { path: '', branch: 'feat-1', dirty: 0, unpushed: 64, source: 'git' }
    g.config = {
        started: 'aaa',
        now: 'bbb',
        changed: true,
        fields: ['deny (restart, resume)'],
    }
    let a = agentIn(mirror(answers({ snap: s })), 'hub')
    assert.equal(a.wt, '—', 'an empty path is no path, never a blank row')
    assert.deepEqual([a.branch, a.dirty, a.unpushed], ['feat-1', 0, 64])
    assert.deepEqual(a.drift, ['deny (restart, resume)'])
    g.git.path = '~/acme/agents/hub'
    g.config.changed = false
    a = agentIn(mirror(answers({ snap: s })), 'hub')
    assert.equal(a.wt, '~/acme/agents/hub')
    assert.equal(a.drift, undefined, 'settings unchanged say nothing')
})

test("an agent's background work is its snapshot's: what still runs, and its subagents", () => {
    const s = structuredClone(snap)
    const g = s.agents.find((a) => a.name === 'hub')
    g.work = [
        {
            kind: 'shell',
            what: 'go test ./...',
            status: 'launched',
            start: '2026-10-21T12:57:00Z',
            end: null,
            tokens: null,
        },
        {
            kind: 'shell',
            what: 'make check',
            status: 'completed',
            start: '2026-10-21T12:30:00Z',
            end: '2026-10-21T12:35:00Z',
            tokens: null,
        },
        {
            kind: 'workflow',
            what: 'review',
            status: 'unknown',
            start: '2026-10-21T12:20:00Z',
            end: null,
            tokens: null,
        },
        {
            kind: 'subagent',
            what: 'Explore: find the gate',
            status: 'running',
            start: '2026-10-21T12:59:00Z',
            end: null,
            tokens: null,
            type: 'Explore',
        },
    ]
    const w = mirror(answers({ snap: s }))
    assert.deepEqual(
        w.SHELLS.hub.map((x) => x.cmd),
        ['go test ./...'],
        'a shell that ended runs no more',
    )
    assert.equal(w.WF.hub, undefined, 'a workflow whose session ended with it is not running')
    assert.deepEqual(
        w.SUBS.hub.map((x) => [x.type, x.desc]),
        [['Explore', 'find the gate']],
        'the type is drawn on its own, not again in the description',
    )
    // an agent whose background was not read says nothing to the fleet's count
    assert.equal(agentIn(w, 'hub').bgU, undefined)
    assert.equal(agentIn(w, 'shop-lead').bgU, true)
})
