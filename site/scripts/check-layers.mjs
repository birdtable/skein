// check-layers: the page's import and content boundaries, as one exit code: text rules over
// comment-stripped source, so they cover what no import graph can say (who may fetch, where
// markup and colours may be written). The rule ids below L-20 keep the numbering of the checker
// this one was modelled on; skein's own start at L-20.
//
// Exit 0 clean, 1 findings, 2 could not run. A file in no layer is a finding.
//
//   node scripts/check-layers.mjs          check src/
//   node scripts/check-layers.mjs --self   the built-in cases that prove each rule bites
//   node scripts/check-layers.mjs --write  write down counts that went down
//   node scripts/check-layers.mjs --write --grow   write down counts that went up (a person types it)
//
// The component folders have their own rules, L-30 to L-34:
// purity, the import matrix, the CSS prefix, a story for each, and one import of the sheets.
// Each forbidden cell of the matrix names its reason.
//
// Three rules are ratchets: a count per rule and file in layers-baseline.json. A count
// above its line fails, a count below it fails until it is written down, and the list only
// grows by --grow. L-13, 300 lines in any authored file; L-24, no `any`; L-25, no raw px.

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, normalize, relative, resolve, sep } from 'node:path'
import { writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const SRC = join(ROOT, 'src')
const BASELINE = join(ROOT, 'scripts', 'layers-baseline.json')
const LIMIT = 300
const WRITE = 'cd site && node scripts/check-layers.mjs --write'

// a component folder is src/components/<Name>/, and holds <Name>.ts, <Name>.element.ts,
// <Name>.css, <Name>.stories.ts and <Name>.test.mjs
const UI =
    /^src\/components\/([A-Z][A-Za-z0-9]*)\/\1(\.element\.ts|\.stories\.ts|\.test\.mjs|\.ts|\.css)$/

/** The component a file under src/components/<Name>/ belongs to, and which of its files it is. */
export function uiOf(rel) {
    const m = UI.exec(rel)
    if (!m) return null
    const kind = {
        '.ts': 'view',
        '.element.ts': 'element',
        '.stories.ts': 'story',
        '.test.mjs': 'test',
        '.css': 'css',
    }[m[2]]
    // StatusStrip draws .status-strip
    return { name: m[1], prefix: m[1].replace(/(?<=.)([A-Z])/g, '-$1').toLowerCase(), kind }
}

/** The layer of a file under site/. */
function layerOf(rel) {
    if (UI.test(rel)) return 'ui'
    if (/^src\/fixtures\/[a-z][a-z0-9-]*\.ts$/.test(rel)) return 'fixture'
    if (/^src\/lib\/source\/[a-z-]+\.ts$/.test(rel)) return 'source'
    if (/^src\/lib\/[a-z][a-z0-9-]*\.ts$/.test(rel)) return 'lib'
    if (/^src\/components\/[A-Z][A-Za-z]+\.astro$/.test(rel)) return 'component'
    if (/^src\/layouts\/[A-Z][A-Za-z]+\.astro$/.test(rel)) return 'layout'
    if (/^src\/pages\/[a-z]+\.astro$/.test(rel)) return 'page'
    if (/^src\/styles\/[a-z]+\.css$/.test(rel)) return 'style'
    return null
}

// Comments out, strings kept: a rule about code never fires on prose, and one about markup
// still reads the templates the markup is written in.
function strip(text, css) {
    let s = text.replace(/\/\*[^]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '))
    if (!css)
        s = s.replace(/(^|[^:'"`\\])\/\/[^\n]*/g, (m, a) => a + ' '.repeat(m.length - a.length))
    return s.replace(/<!--[^]*?-->/g, (m) => m.replace(/[^\n]/g, ' '))
}

const COLOUR =
    /(?:^|[\s:=(,"'`])#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})(?![\w-])|\b(?:rgba?|hsla?|oklch|lab|lch)\(/
// the reference's generator, held line for line to it (test/generator.test.mjs), and the
// contract's types, written from api.go field for field
const EXEMPT_LINES = new Set(['src/lib/source/demo-world.ts', 'src/lib/types.ts'])
const ANY = /(?:[:<|&,(=]|\bas|\bextends)\s*any\b|\bany\s*(?:\[\]|>)/g
const PX = /(?<![\w.-])-?(?:\d+\.?\d*|\.\d+)px\b/g

/** Every finding for one file, as [rule, message]. */
export function check(rel, text) {
    const out = []
    const layer = layerOf(rel)
    if (!layer) return [['L-0', 'in no layer: no rule ran against it']]
    const s = strip(text, layer === 'style' || rel.endsWith('.css'))
    const has = (re) => re.test(s)
    // L-1: only the sources ask anything over the network
    if (
        layer !== 'source' &&
        has(/\bfetch\s*\(|\bnew\s+EventSource\b|\bXMLHttpRequest\b|\bWebSocket\b/)
    )
        out.push(['L-1', 'asks over the network outside src/lib/source'])
    // L-3: the sources are opened through sources.ts alone
    if (rel !== 'src/lib/sources.ts' && layer !== 'source' && has(/from\s+['"]\.\/source\//))
        out.push(['L-3', 'imports a source directly; only sources.ts may'])
    // L-7: a colour is written only in the palette
    // (the reference's generator excepted: its tickets are written #215, and its test holds it)
    if (rel !== 'src/styles/palette.css' && !EXEMPT_LINES.has(rel) && COLOUR.test(s))
        out.push(['L-7', 'writes a colour outside styles/palette.css'])
    // L-9: a link to another site opens with no opener and no referrer
    for (const m of s.matchAll(/<a\b[^>]*target="_blank"[^>]*>/g))
        if (!/rel="noopener noreferrer"/.test(m[0]))
            out.push(['L-9', 'a target="_blank" link without rel="noopener noreferrer"'])
    // L-10: markup is written only by dom.ts's put(), and taken as it is only by html.ts's raw()
    if (
        rel !== 'src/lib/dom.ts' &&
        has(/\.(?:innerHTML|outerHTML)\s*=|insertAdjacentHTML|document\.write\(/)
    )
        out.push(['L-10', 'writes markup outside dom.ts put()'])
    if (rel !== 'src/lib/html.ts' && has(/\braw\s*\(/)) out.push(['L-10', 'raw() outside html.ts'])
    // L-12: main.ts imports and calls, and defines nothing
    if (rel === 'src/lib/main.ts' && has(/\bfunction\b|=>/))
        out.push(['L-12', 'main.ts defines a function'])
    // L-20: the policy refuses inline handlers and style attributes; markup writes data-css
    if (layer !== 'style' && has(/\son[a-z]+\s*=\s*["'{]/))
        out.push(['L-20', 'an inline event handler attribute'])
    if ((layer === 'lib' || layer === 'source') && has(/<[a-z][^<>`]*\sstyle="/))
        out.push(['L-20', 'a style attribute in markup: write data-css'])
    // L-21: nothing is loaded from another site: the page works offline, behind tailscale serve
    if (has(/<script[^>]+src="https?:|<link[^>]+href="https?:|@import\s+(?:url\()?['"]?https?:/))
        out.push(['L-21', 'loads a file from another site'])
    // L-22: every link and asset the page writes is relative, so a prefix in front of it holds
    if ((layer === 'lib' || layer === 'source') && has(/\b(?:href|src|action)="\/(?!\/)/))
        out.push(['L-22', 'an absolute path: write it relative to the root'])
    // L-23: a TypeScript check is never switched off, but in the reference's own generator
    if (/@ts-nocheck|@ts-ignore/.test(text) && rel !== 'src/lib/source/demo-world.ts')
        out.push(['L-23', 'switches the type check off'])
    // L-26: no island and no scoped variable: the page ships no framework, and a value reaches
    // CSS through a custom property written by dom.ts
    if (rel.endsWith('.astro') && has(/\sclient:[a-z]+|\bdefine:vars\b/))
        out.push(['L-26', 'a client: directive or define:vars in an .astro file'])
    if (layer === 'ui') out.push(...checkUi(rel, s))
    // L-34: Page.astro imports every component's sheet once, by a glob, so none is emitted twice
    if (rel === 'src/layouts/Page.astro' && !GLOB.test(text.replace(/^\s*\/\/.*$/gm, '')))
        out.push([
            'L-34',
            "Page.astro does not import component CSS with import.meta.glob('../components/**/*.css', {eager: true})",
        ])
    if (has(/(?:\bimport\s+|\bfrom\s+)['"][^'"]*components\/[^'"]*\.css['"]/))
        out.push(['L-34', "imports a component's sheet; only Page.astro's glob imports them"])
    return out
}

const GLOB =
    /import\.meta\.glob\(\s*['"]\.\.\/components\/\*\*\/\*\.css['"]\s*,\s*\{\s*eager\s*:\s*true\s*\}\s*\)/

// what a component may read of the page's tokens: its own hooks (--<name>-*), its internals
// (--_*), and the semantic roles and steps
const SEMANTIC =
    /^--(?:bg|fg|ink|muted|faint|line|surface|sunk|action|action-soft|attn|attn-soft|bad|bad-soft|good|shadow|(?:s|t|r|cat)-\d+)$/

// the one place each cell of V-4's matrix is named: what a file in a component folder may
// import, and why anything else may not
const VIEW_LIB = new Set(['html', 'format', 'types'])

function importsOf(s) {
    return [...s.matchAll(/(?:\bfrom\s*|\bimport\s*\(?\s*)['"]([^'"]+)['"]/g)].map((m) => m[1])
}

/** The reason an import is forbidden to a file of this kind, or '' where it is allowed. */
function forbidden(rel, ui, spec) {
    if (!spec.startsWith('.')) {
        if (/^lit-html(?:\/|$)/.test(spec))
            return ui.kind === 'story' ? 'a story imports only its component and the fixtures' : ''
        if (spec.startsWith('node:') && ui.kind === 'test') return ''
        return 'a component imports the template helper, the format helpers and the types, not a package'
    }
    const to = normalize(join(dirname(rel), spec))
        .split(sep)
        .join('/')
        .replace(/\.(?:ts|mjs|js)$/, '')
    const own = `src/components/${ui.name}/${ui.name}`
    const lib = /^src\/lib\/([a-z0-9-]+(?:\/[a-z0-9-]+)*)$/.exec(to)
    if (/^src\/fixtures\/[a-z][a-z0-9-]*$/.test(to))
        return ui.kind === 'view' || ui.kind === 'element'
            ? 'a component draws what it is given: fixtures are for stories and tests'
            : ''
    if (to === own || (ui.kind === 'test' && to === `${own}.stories`))
        return ui.kind === 'story' || ui.kind === 'test' || ui.kind === 'element'
            ? ''
            : 'a component imports nothing of its own folder'
    if (ui.kind === 'story' || ui.kind === 'test')
        return 'a story imports only its component and the fixtures'
    if (lib && /^(?:state|sources|source\/.+)$/.test(lib[1]))
        return 'a component reads no state and no source: it draws what it is given'
    if (lib && VIEW_LIB.has(lib[1])) return ''
    if (/^src\/(?:pages|layouts)\//.test(to) || /^src\/components\/[A-Za-z]+(?:\.astro)?$/.test(to))
        return 'a component never imports a screen'
    if (/^src\/components\//.test(to))
        return 'components do not import each other: one flat tier, then screens'
    return 'a component imports the template helper, the format helpers and the types, and nothing else'
}

// V-3 purity, V-4 the matrix, V-13 the sheet, over comment-stripped text
function checkUi(rel, s) {
    const ui = uiOf(rel)
    const out = []
    if (ui.kind === 'css') {
        out.push(...checkSheet(ui, s).map((m) => ['L-32', m]))
        return out
    }
    // the element is the one file with behaviour of its own, so it may touch the document
    if (
        ui.kind !== 'element' &&
        ui.kind !== 'test' &&
        /\b(?:document|window|globalThis)\s*[.[]|\btypeof\s+(?:document|window)\b|\b(?:localStorage|sessionStorage|indexedDB)\b/.test(
            s,
        )
    )
        out.push([
            'L-30',
            'touches document, window or storage: a component draws only what it is given',
        ])
    for (const spec of importsOf(s)) {
        const why = forbidden(rel, ui, spec)
        if (why) out.push(['L-31', `imports ${spec}: ${why}`])
    }
    return out
}

/** The findings in one component sheet, as messages: V-13's prefix and its tokens. */
function checkSheet(ui, s) {
    const out = []
    const head = new RegExp(`^\\.${ui.prefix}(?![A-Za-z0-9])`)
    // blocks: a prelude, then { ... }; at-rules that wrap rules are looked into, and keyframes' steps are not selectors
    const stack = []
    let prelude = ''
    for (let i = 0; i < s.length; i++) {
        const c = s[i]
        if (c === '{') {
            const p = prelude.trim()
            const top = stack[stack.length - 1]
            let kind = 'rule'
            if (p.startsWith('@')) {
                kind = /^@(?:keyframes|font-face|property)/.test(p) ? 'opaque' : 'wrap'
                if (/^@keyframes/.test(p) && !new RegExp(`^@keyframes\\s+${ui.prefix}-`).test(p))
                    out.push(`${p} is not named ${ui.prefix}-*`)
            } else if (top !== 'opaque') {
                const nested = top === 'rule'
                for (const sel of splitTop(p))
                    if (nested ? !sel.startsWith('&') : !head.test(sel))
                        out.push(`selector ${sel} does not start with .${ui.prefix}`)
            }
            stack.push(kind)
            prelude = ''
        } else if (c === '}') {
            stack.pop()
            prelude = ''
        } else if (c === ';') prelude = ''
        else prelude += c
    }
    for (const m of s.matchAll(/(--[\w-]+)\s*:/g))
        if (!m[1].startsWith('--_') && !m[1].startsWith(`--${ui.prefix}-`))
            out.push(`declares ${m[1]}: a hook is --${ui.prefix}-*, an internal --_*`)
    for (const m of s.matchAll(/var\(\s*(--[\w-]+)/g))
        if (!m[1].startsWith('--_') && !m[1].startsWith(`--${ui.prefix}-`) && !SEMANTIC.test(m[1]))
            out.push(`reads ${m[1]}: only semantic tokens and its own --${ui.prefix}-* hooks`)
    return out
}

// a selector list split at its top-level commas
function splitTop(p) {
    const out = []
    let depth = 0
    let cur = ''
    for (const c of p) {
        if (c === '(' || c === '[') depth++
        if (c === ')' || c === ']') depth--
        if (c === ',' && !depth) {
            out.push(cur.trim())
            cur = ''
        } else cur += c
    }
    out.push(cur.trim())
    return out.filter(Boolean)
}

/** The component folders in this list of files that have no stories file, as L-33 findings. */
export function missingStories(rels) {
    const all = new Set(rels)
    const out = []
    const seen = new Set()
    for (const rel of rels) {
        const m = /^src\/components\/([A-Z][A-Za-z0-9]*)\//.exec(rel)
        if (!m || seen.has(m[1])) continue
        seen.add(m[1])
        if (!all.has(`src/components/${m[1]}/${m[1]}.stories.ts`))
            out.push(`src/components/${m[1]}: L-33 has no ${m[1]}.stories.ts`)
    }
    return out
}

/** What a file counts for each ratcheted rule, as {rule: n}, zero left out. */
export function counts(rel, text) {
    const out = {}
    const physical = text === '' ? 0 : text.split('\n').length - (text.endsWith('\n') ? 1 : 0)
    if (physical > LIMIT) out['L-13'] = physical
    if (/\.(?:ts|astro)$/.test(rel)) {
        const n = (strip(text, false).match(ANY) || []).length
        if (n) out['L-24'] = n
    }
    if (rel.endsWith('.css') && rel !== 'src/styles/palette.css') {
        const n = (strip(text, true).match(PX) || []).length
        if (n) out['L-25'] = n
    }
    return out
}

const WORD = {
    'L-13': (n, was) =>
        `${n} lines; the limit is ${LIMIT}${was ? ` and the list holds ${was}` : ''}`,
    'L-24': (n, was) => `${n} \`any\`${was ? `; the list holds ${was}` : ', and none is allowed'}`,
    'L-25': (n, was) => `${n} raw px${was ? `; the list holds ${was}` : ', and none is allowed'}`,
}

/**
 * Held against the baseline, the counts: what fails, as lines, and the counts a --write would
 * hold. `found` and `base` are {file: {rule: n}}; a count above its line is new, below it is
 * a count nobody wrote down.
 */
export function ratchet(found, base) {
    const errs = []
    const next = {}
    let grew = false
    for (const rel of new Set([...Object.keys(found), ...Object.keys(base)])) {
        for (const rule of new Set([
            ...Object.keys(found[rel] || {}),
            ...Object.keys(base[rel] || {}),
        ])) {
            const n = (found[rel] || {})[rule] || 0
            const was = (base[rel] || {})[rule] || 0
            if (n) (next[rel] ||= {})[rule] = n
            if (n > was) {
                grew = true
                errs.push(`${rel}: ${rule} ${WORD[rule](n, was)}`)
            } else if (n < was)
                errs.push(
                    `${rel}: ${rule} went down from ${was} to ${n}: write it down with \`${WRITE}\``,
                )
        }
    }
    return { errs, next, grew }
}

function readBaseline() {
    try {
        return JSON.parse(readFileSync(BASELINE, 'utf8'))
    } catch (e) {
        console.error('check-layers: cannot read ' + BASELINE + ': ' + e.message)
        process.exit(2)
    }
}

function files(dir) {
    const out = []
    for (const n of readdirSync(dir)) {
        const p = join(dir, n)
        if (statSync(p).isDirectory()) out.push(...files(p))
        else out.push(p)
    }
    return out
}

// each rule bites on a case written to break it, and holds still on one that keeps it
const SELF = [
    ['src/lib/panel.ts', 'fetch("api")', 'L-1'],
    ['src/lib/panel.ts', "import { demo } from './source/demo'", 'L-3'],
    ['src/lib/panel.ts', 'const c = "#ff0000"', 'L-7'],
    ['src/styles/base.css', 'a{color:rgb(1,2,3)}', 'L-7'],
    ['src/lib/panel.ts', 'markup`<a href="x" target="_blank" rel="noopener">`', 'L-9'],
    ['src/lib/panel.ts', 'el.innerHTML = s', 'L-10'],
    ['src/lib/panel.ts', 'raw(s)', 'L-10'],
    ['src/lib/main.ts', 'const f = () => 1', 'L-12'],
    ['src/lib/panel.ts', 'markup`<b onclick="x()">`', 'L-20'],
    ['src/lib/panel.ts', 'markup`<b style="color:red">`', 'L-20'],
    [
        'src/layouts/Page.astro',
        '<link rel="stylesheet" href="https://fonts.example/x.css">',
        'L-21',
    ],
    ['src/lib/panel.ts', 'markup`<a href="/p/x/">`', 'L-22'],
    ['src/lib/panel.ts', '// @ts-nocheck', 'L-23'],
    ['src/lib/Panel.TS', 'x', 'L-0'],
    ['src/components/Panel.astro', '<Chat client:load />', 'L-26'],
    ['src/components/Panel.astro', '<style define:vars={{ a }}>', 'L-26'],
    // V-3, purity
    ['src/components/NeedsCard/NeedsCard.ts', 'const w = window.innerWidth', 'L-30'],
    ['src/components/NeedsCard/NeedsCard.ts', 'document.querySelector("a")', 'L-30'],
    ['src/components/NeedsCard/NeedsCard.ts', 'const k = localStorage.getItem("a")', 'L-30'],
    ['src/components/NeedsCard/NeedsCard.stories.ts', 'const w = window.top', 'L-30'],
    // V-4, the matrix: each forbidden cell
    ['src/components/NeedsCard/NeedsCard.ts', "import { V } from '../../lib/state'", 'L-31'],
    ['src/components/NeedsCard/NeedsCard.ts', "import { open } from '../../lib/sources'", 'L-31'],
    [
        'src/components/NeedsCard/NeedsCard.ts',
        "import { demo } from '../../lib/source/demo'",
        'L-31',
    ],
    ['src/components/NeedsCard/NeedsCard.ts', "import P from '../../layouts/Page.astro'", 'L-31'],
    ['src/components/NeedsCard/NeedsCard.ts', "import { x } from '../AgentRow/AgentRow'", 'L-31'],
    ['src/components/NeedsCard/NeedsCard.ts', "import { x } from '../../lib/panel'", 'L-31'],
    ['src/components/NeedsCard/NeedsCard.ts', "import { x } from 'left-pad'", 'L-31'],
    ['src/components/NeedsCard/NeedsCard.ts', "import { x } from '../../fixtures/world'", 'L-31'],
    [
        'src/components/NeedsCard/NeedsCard.stories.ts',
        "import { x } from '../../lib/format'",
        'L-31',
    ],
    [
        'src/components/NeedsCard/NeedsCard.stories.ts',
        "import { x } from '../AgentRow/AgentRow'",
        'L-31',
    ],
    ['src/components/NeedsCard/NeedsCard.test.mjs', "import { x } from '../../lib/state'", 'L-31'],
    // V-13, the sheet
    ['src/components/NeedsCard/NeedsCard.css', '.card{color:var(--ink)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-card,.row{color:var(--ink)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-cards{color:var(--ink)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '@media (width>1px){.b{color:var(--ink)}}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-card{--accent:var(--ink)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-card{color:var(--agent-row-tone)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-card{color:var(--navy)}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '@keyframes pulse{0%{opacity:0}}', 'L-32'],
    ['src/components/NeedsCard/NeedsCard.css', '.needs-card{color:#fff}', 'L-7'],
    // the sheets are imported once, by Page.astro's glob
    ['src/layouts/Page.astro', "import '../styles/home.css'", 'L-34'],
    [
        'src/layouts/Page.astro',
        "import '../components/NeedsCard/NeedsCard.css'\nimport.meta.glob('../components/**/*.css', {eager: true})",
        'L-34',
    ],
    ['src/components/Panel.astro', "import '../components/NeedsCard/NeedsCard.css'", 'L-34'],
    ['src/components/NeedsCard/Other.ts', 'x', 'L-0'],
]
// the ratcheted rules: a text, and what it must count
const SELF_COUNTS = [
    ['src/styles/panel.css', 'a\n'.repeat(301), 'L-13', 301],
    ['src/lib/panel.ts', 'a\n'.repeat(300), 'L-13', 0],
    ['src/components/Panel.astro', 'a\n'.repeat(301), 'L-13', 301],
    ['src/lib/panel.stories.ts', 'a\n'.repeat(302), 'L-13', 302],
    [
        'src/lib/panel.ts',
        'let a: any\nconst b = x as any\nconst c: Record<string, any> = {}\nlet d: any[]',
        'L-24',
        4,
    ],
    ['src/lib/panel.ts', '// any of them\nconst s = "any"\nconst many = 1', 'L-24', 0],
    ['src/styles/panel.css', 'a{margin:4px 0 -2px;top:.5px}', 'L-25', 3],
    ['src/styles/panel.css', '/* 4px */ a{margin:var(--s-1);width:4rem}', 'L-25', 0],
    ['src/styles/palette.css', ':root{--s-1:4px}', 'L-25', 0],
]
const CLEAN = [
    [
        'src/components/NeedsCard/NeedsCard.ts',
        "import { html } from '../../lib/html'\nimport { ago } from '../../lib/format'\nimport type { Agent } from '../../lib/types'\nimport { render } from 'lit-html'\n// window and document in prose\nconst s = 'the document'",
    ],
    [
        'src/components/NeedsCard/NeedsCard.element.ts',
        "import { render } from './NeedsCard'\ndocument.addEventListener('x', () => 1)",
    ],
    [
        'src/components/NeedsCard/NeedsCard.stories.ts',
        "import { render } from './NeedsCard'\nimport { agents } from '../../fixtures/world'",
    ],
    [
        'src/components/NeedsCard/NeedsCard.test.mjs',
        "import test from 'node:test'\nimport { render } from './NeedsCard.ts'\nimport * as stories from './NeedsCard.stories.ts'",
    ],
    [
        'src/components/NeedsCard/NeedsCard.css',
        '@layer components{.needs-card{--_gap:var(--s-2);--needs-card-tone:var(--attn);color:var(--ink);padding:var(--_gap)}.needs-card:hover,.needs-card__title{color:var(--needs-card-tone)}@media (width>1rem){.needs-card .row{margin:0}}@keyframes needs-card-pulse{0%{opacity:0}to{opacity:1}}}',
    ],
    [
        'src/layouts/Page.astro',
        "import '../styles/home.css'\nimport.meta.glob('../components/**/*.css', {eager: true})",
    ],
    [
        'src/lib/panel.ts',
        "// fetch('api') in prose\nconst s = markup`<i data-css=\"width:3px\">`\nel.querySelector('#top')",
    ],
    ['src/styles/palette.css', ':root{--bg:#f4f5f6}'],
    ['src/lib/dom.ts', 'el.innerHTML = String(m)'],
    ['src/lib/panel.ts', 'markup`<a href="${u}" target="_blank" rel="noopener noreferrer">`'],
]

if (process.argv.includes('--self')) {
    let bad = 0
    for (const [rel, text, rule] of SELF)
        if (!check(rel, text).some(([r]) => r === rule)) {
            bad++
            console.error(
                `self: ${rule} did not bite on ${rel}: ${JSON.stringify(text.slice(0, 40))}`,
            )
        }
    for (const [rel, text] of CLEAN) {
        const f = check(rel, text)
        if (f.length) {
            bad++
            console.error(
                `self: a clean case in ${rel} found ${f.map((x) => x.join(' ')).join('; ')}`,
            )
        }
    }
    for (const [rel, text, rule, n] of SELF_COUNTS) {
        const got = counts(rel, text)[rule] || 0
        if (got !== n) {
            bad++
            console.error(
                `self: ${rule} counted ${got}, not ${n}, in ${rel}: ${JSON.stringify(text.slice(0, 40))}`,
            )
        }
    }
    const stories = [
        [
            ['src/components/NeedsCard/NeedsCard.ts', 'src/components/NeedsCard/NeedsCard.css'],
            1,
            'a folder without stories',
        ],
        [
            [
                'src/components/NeedsCard/NeedsCard.ts',
                'src/components/NeedsCard/NeedsCard.stories.ts',
            ],
            0,
            'a folder with them',
        ],
        [['src/components/Panel.astro'], 0, 'a flat screen part'],
    ]
    for (const [rels, want, what] of stories)
        if (missingStories(rels).length !== want) {
            bad++
            console.error(`self: L-33 is wrong for ${what}`)
        }
    // the ratchet: new fails, lower fails until written, a held count and a smaller list pass
    const R = [
        [{ 'a.css': { 'L-13': 301 } }, { 'a.css': { 'L-13': 300 } }, 1, 'a count above its line'],
        [{ 'a.css': { 'L-13': 301 } }, {}, 1, 'a file not on the list'],
        [
            { 'a.css': { 'L-13': 299 } },
            { 'a.css': { 'L-13': 300 } },
            1,
            'a count nobody wrote down',
        ],
        [{}, { 'a.css': { 'L-13': 300 } }, 1, 'a file gone from the tree'],
        [{ 'a.css': { 'L-13': 300 } }, { 'a.css': { 'L-13': 300 } }, 0, 'a count held'],
        [{}, {}, 0, 'nothing'],
    ]
    for (const [found, base, want, what] of R)
        if (ratchet(found, base).errs.length !== want) {
            bad++
            console.error(`self: the ratchet is wrong for ${what}`)
        }
    if (
        !ratchet({ 'a.css': { 'L-24': 2 } }, { 'a.css': { 'L-24': 1 } }).grew ||
        ratchet({}, { 'a.css': { 'L-24': 1 } }).grew
    ) {
        bad++
        console.error('self: the ratchet does not tell growth from a fall')
    }
    console.log(
        bad
            ? `check-layers --self: ${bad} failed`
            : `check-layers --self: ${SELF.length + CLEAN.length + SELF_COUNTS.length + stories.length + R.length + 1} cases hold`,
    )
    process.exit(bad ? 1 : 0)
}

let all
try {
    all = files(SRC)
} catch (e) {
    console.error('check-layers: cannot read src/: ' + e.message)
    process.exit(2)
}
const found = []
const tally = {}
for (const p of all) {
    const rel = relative(ROOT, p).split(sep).join('/')
    let text
    try {
        text = readFileSync(p, 'utf8')
    } catch (e) {
        found.push(`${rel}: cannot be read: ${e.message}`)
        continue
    }
    for (const [rule, msg] of check(rel, text)) found.push(`${rel}: ${rule} ${msg}`)
    const c = counts(rel, text)
    if (Object.keys(c).length) tally[rel] = c
}
found.push(...missingStories(all.map((p) => relative(ROOT, p).split(sep).join('/'))))
const held = ratchet(tally, readBaseline())
if (process.argv.includes('--write')) {
    if (held.grew && !process.argv.includes('--grow')) {
        for (const e of held.errs) console.error(e)
        console.error(
            'check-layers: a count went up; --write alone only lowers. Fix it, or a person types --grow',
        )
        process.exit(1)
    }
    const sorted = Object.fromEntries(
        Object.keys(held.next)
            .sort()
            .map((k) => [k, held.next[k]]),
    )
    writeFileSync(BASELINE, JSON.stringify(sorted, null, 4) + '\n')
    console.log(`check-layers: ${Object.keys(sorted).length} files written to the list`)
    if (!found.length) process.exit(0)
} else found.push(...held.errs)
for (const f of found) console.error(f)
console.log(
    found.length
        ? `check-layers: ${found.length} findings`
        : `check-layers: ${all.length} files, clean`,
)
process.exit(found.length ? 1 : 0)
