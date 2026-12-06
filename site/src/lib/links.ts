// Where the page's links go: the server's paths, relative to the page's root,
// so a prefix in front of it holds. The design's own links were ?project=<name>; the example
// data keeps ?demo=1 on every link, so a page opened on it stays on it.

import { V } from './state'

const keep = (q: URLSearchParams): string => {
    if (V.demo) q.set('demo', '1')
    const s = q.toString()
    return s ? '?' + s : ''
}
/** The home: every project on this machine. */
export const homeHref = (): string =>
    (V.root === './' ? './' : V.root) + keep(new URLSearchParams())
/** A project's page, and an agent selected in it. */
export function projHref(project: string, agent?: string): string {
    const q = new URLSearchParams()
    if (agent) q.set('agent', agent)
    return `${V.root}p/${encodeURIComponent(project)}/${keep(q)}`
}
