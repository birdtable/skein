// Markup as a type: markup`` escapes every value put
// into it, and put() in dom.ts takes nothing else, so a transcript's text cannot become
// markup by being concatenated (check-layers L-10). The tag is not called `html` because
// prettier formats any template tagged `html` as HTML and re-indents the text it draws.

import { esc, UNREAD } from './format'

/** Markup the page made itself, from a markup`` template or raw(). The string is private,
 *  so no plain string has this type. */
class Html {
    readonly #s: string
    constructor(s: string) {
        this.#s = s
    }
    toString(): string {
        return this.#s
    }
}
export type { Html }

/** What a markup`` template takes: text and numbers (escaped), markup, and lists of these. */
export type Value = Html | string | number | boolean | null | undefined | readonly Value[]

// Every value prints as a template literal prints it, escaped, except markup, which is put
// as it is, and a list, whose items follow one another.
const text = (v: Value): string =>
    v instanceof Html ? String(v) : Array.isArray(v) ? v.map(text).join('') : plain(String(v))
// make parity sets the flag: a plain string that looks like markup was meant as markup, and
// the page would show its tags as text
const plain = (s: string): string => {
    if (
        (globalThis as { __markupCheck?: boolean }).__markupCheck &&
        /<\/?[a-z][a-z0-9]*[ >]/.test(s)
    )
        console.error('markup as text: ' + s.slice(0, 80))
    return esc(s)
}

/** Markup with every value escaped, unless it is already Html. */
export const markup = (parts: TemplateStringsArray, ...values: Value[]): Html => {
    let s = parts[0] ?? ''
    values.forEach((v, i) => {
        s += text(v) + (parts[i + 1] ?? '')
    })
    return new Html(s)
}

/** Markup taken as it is. Only for markup the page itself wrote, never for a value it read;
 *  each use says why its string is safe. */
export const raw = (s: string): Html => new Html(s)

export const isHtml = (v: unknown): v is Html => v instanceof Html

/** A list joined by sep, as markup: each item and the separator escaped unless markup. Empty
 *  when the list is, as a joined string is, so `joinM(rows, '') || fallback` reads as it does. */
export const joinM = (list: readonly Value[], sep: Value): Html | '' => {
    const s = list.map(text).join(text(sep))
    return s ? new Html(s) : ''
}

/** R5: a value nobody read is the dash, with "unread" and the reason as its readout. */
export const ur = (why?: string): Html =>
    markup`<span class="ur" title="${'unread: ' + (why || 'nothing read this')}" data-tip="${'unread|' + (why || 'nothing read this')}">${UNREAD}</span>`

/** v as text, or the unread dash when it is null or empty. */
export const or = (v: Value, why?: string): Html => (v == null || v === '' ? ur(why) : markup`${v}`)

/** A link the contract hands the page (Open.claude), as an element may draw it: https only,
 *  so a reader's value can never be javascript: or data:, or '' when it is not one. */
export const linkOf = (url: string | null | undefined): string => {
    if (!url) return ''
    try {
        const u = new URL(url)
        return u.protocol === 'https:' ? u.href : ''
    } catch {
        return ''
    }
}

/** A list the server sent, or none: Go writes an empty list as null. */
export const arr = <T>(x: readonly T[] | null | undefined): T[] => (x ? [...x] : [])
