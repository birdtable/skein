// Small helpers for the page's own markup: the one place
// the page writes markup (put, check-layers L-10), and the storage that may be blocked.

import { isHtml, type Html } from './html'

/** An element the static markup always has; throws if a component lost it. */
export function $<T extends Element = HTMLElement>(id: string): T {
    const el = document.getElementById(id)
    if (!el) throw new Error('missing #' + id)
    return el as unknown as T
}
/** Writes markup into an element, as the design writes innerHTML, and sets the styles its
 *  data-css attributes ask for (styles below). Takes Html only (S1). */
export function put(el: Element, m: Html): void {
    if (!isHtml(m)) throw new TypeError('put() takes Html')
    el.innerHTML = String(m)
    styles(el)
}

// The policy allows no style attribute in markup (style-src 'self'), so a template writes
// data-css and this sets it through the CSSOM, which the policy allows. Its values are the
// page's own numbers and tokens; text read from a source is never put there.
export function styles(root: ParentNode): void {
    root.querySelectorAll<HTMLElement | SVGElement>('[data-css]').forEach((e) => {
        e.style.cssText = e.dataset['css'] ?? ''
    })
}

export const NS = 'http://www.w3.org/2000/svg'

/** A saved value from localStorage, or null when unset or when storage is blocked. */
export function readStored(k: string): string | null {
    try {
        return localStorage.getItem(k)
    } catch {
        /* storage blocked: the page works without it */
    }
    return null
}
/** Saves to localStorage; does nothing when storage is blocked (private windows). */
export function writeStored(k: string, v: string): void {
    try {
        localStorage.setItem(k, v)
    } catch {
        /* storage blocked: the page works without it */
    }
}

export const lessMotion = (): boolean => matchMedia('(prefers-reduced-motion: reduce)').matches
const mqN = matchMedia('(max-width:1099px)')
export const narrow = (): boolean => mqN.matches
