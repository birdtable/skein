// The example data is the approved design's own generator (src/lib/source/demo-world.ts):
// every line of it is a line of the reference's script (site/test/reference/view.html), but
// for the few edits listed here, each where the generator reads the page through a hook or
// hands back what the page draws. Spacing and the parentheses TypeScript wants around an
// arrow's one parameter are not differences.

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const norm = (l) => l.replace(/\s+/g, '').replace(/\((\w+)\)=>/g, '$1=>')
const html = read('./reference/view.html')
const ref = new Set(
    html
        .slice(html.indexOf('<script>') + 8, html.lastIndexOf('</script>'))
        .split('\n')
        .map(norm),
)
const src = read('../src/lib/source/demo-world.ts').split('\n')
const body = src.slice(src.findIndex((l) => l.startsWith('export function world')) + 1)

// the edits, each by a piece of its line: the hooks, and the live tick's account of itself
const EDITS = [
    'constliveEnd=()=>hooks.liveEnd(),W=()=>hooks.W();',
    'constQ=QUERY;',
    'constpresent=a=>stateAt(a,hooks.past()?hooks.T():NOWM)!==null;',
    'constvis=A.filter(a=>hooks.visible(a.id))',
    'consttold=[];if(hooks.past())returntold;',
    'tick++;A.forEach(a=>{constx=hooks.xOf(a.id);',
    'told.push(`${byId[f].n}→${byId[to].n}:${s}`);',
    "constl=byId.list;l.s='working';",
    "constl=byId.labl;l.s='exited';",
    'returntold;',
    'return{ST,ORDER,RUNNING,',
    'mclock,mm,dayStart,PAUSES,',
    'MACHINE,PORTS,ROLEOF,resAt,',
    'constLIVEEV=[];',
]

test("every line of the example data's generator is the reference's, or a listed edit", () => {
    const extra = body
        .map(norm)
        .filter((l) => l && l !== '}' && !ref.has(l) && !EDITS.some((e) => l.includes(e)))
    assert.deepEqual(extra, [])
})

test('every listed edit is still there, so the list cannot hide a new one', () => {
    const all = body.map(norm).join('\n')
    for (const e of EDITS) assert.ok(all.includes(e), 'no longer in the generator: ' + e)
})

test('a line changed in the generator is caught', () => {
    const changed = norm('  const MACHINE = {ramGB:64, cores:10, osGB:6.2, swapGB:0.8};')
    assert.ok(!ref.has(changed))
})
