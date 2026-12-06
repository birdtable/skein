// The markup template and the one writer's rules (src/lib/html.ts): every value is escaped
// unless it is already markup, and a link the contract hands the page is https or nothing.

import assert from 'node:assert/strict'
import { test } from 'node:test'

import { isHtml, linkOf, markup, or, raw, ur } from '../src/lib/html.ts'
import { esc } from '../src/lib/format.ts'

const HOSTILE = `<img src=x onerror="window.__pwned=1">'"\`&`

test('a value in a template is escaped, in text and in a quoted attribute', () => {
    const s = String(markup`<b title="${HOSTILE}">${HOSTILE}</b>`)
    assert.ok(!s.includes('<img'))
    assert.ok(!/title="[^"]*"[^>]*onerror/.test(s), 'the attribute was broken out of')
    assert.equal(
        esc(HOSTILE),
        '&#60;img src=x onerror=&#34;window.__pwned=1&#34;&#62;&#39;&#34;&#96;&#38;',
    )
})

test('markup nests unescaped, lists join, and a value prints as a template literal prints it', () => {
    const inner = markup`<i>${HOSTILE}</i>`
    assert.equal(String(markup`<b>${inner}</b>`), '<b><i>' + esc(HOSTILE) + '</i></b>')
    assert.equal(
        String(markup`[${null}${undefined}${false}${[1, 'a<']}]`),
        '[nullundefinedfalse1a&#60;]',
    )
})

test('only markup`` and raw() make markup; a string is not', () => {
    assert.ok(isHtml(markup`x`))
    assert.ok(isHtml(raw('x')))
    assert.ok(!isHtml('<b>x</b>'))
})

test('a value nobody read is the dash with "unread", never 0 (R5)', () => {
    assert.match(
        String(ur('the spool is not read')),
        /^<span class="ur" title="unread: the spool is not read" data-tip="unread\|the spool is not read">—<\/span>$/,
    )
    assert.equal(String(or(null)), String(ur()))
    assert.equal(String(or('')), String(ur()))
    assert.equal(String(or(0)), '0', 'a 0 the reader said is drawn as 0')
})

test('a link from the contract is https or nothing', () => {
    assert.equal(linkOf('https://example.com/session/1'), 'https://example.com/session/1')
    for (const bad of [
        'javascript:alert(1)',
        'JAVASCRIPT:alert(1)',
        'data:text/html,x',
        'http://x.example',
        '//x.example',
        '',
        null,
        'not a url',
    ])
        assert.equal(linkOf(bad), '', String(bad))
})
