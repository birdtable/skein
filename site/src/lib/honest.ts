// What the page says of itself and of a value nobody read, outside the example data: no
// "mock-up", no example name, no design default (real mode). The
// reasons a value was not read are the answer's own `unread` list.

import { V } from './state'
import { markup, ur, type Html, type Value } from './html'
import type { Unread } from './types'

/** The line under a view: the example data's, or what the page is when it reads a machine. */
export const footLine = (demo: string): Html =>
    V.demo ? markup`${demo}` : markup`Read from Claude's own files, no database (v1).`

/** Why an answer could not say something: the reason from its unread list that names it. */
export function why(list: readonly Unread[] | null | undefined, ...words: string[]): string {
    const has = (x: Unread, w: string): boolean =>
        (x.what + ' ' + x.why).toLowerCase().includes(w.toLowerCase())
    const u = (list ?? []).find((x) => words.some((w) => has(x, w)))
    return u ? u.why : 'nothing read this'
}
/** v drawn by f, or the dash with its reason when v was not read. */
export const shown = <T>(v: T | null | undefined, f: (x: T) => Value, reason: string): Value =>
    v == null ? ur(reason) : f(v)
