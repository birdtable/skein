import { V, got } from './state'

/** How long after a failed request of the first view's the page asks again, by how many times it
 *  has failed in a row: 5, 10, 20 s, then 60 s at most (#183). */
export const backoff = (n: number): number => Math.min(60000, 5000 * 2 ** n)
const fails: Record<string, number> = {}
const timers: Record<string, ReturnType<typeof setTimeout>> = {}

/** Drops what is waiting to ask for `what` again; `timerOnly` keeps its count of failures. */
export function forget(what: string, timerOnly = false): void {
    clearTimeout(timers[what])
    if (!timerOnly) delete fails[what]
}

// asks again for what failed, on its own, while the page is shown; a hidden page waits to be
// shown (#159). Retry stays: a click asks at once and the pending ask is dropped.
export function again(what: string, retry: (what: string) => void): void {
    if (V.demo) return
    clearTimeout(timers[what])
    const n = (fails[what] = (fails[what] ?? 0) + 1) - 1
    timers[what] = setTimeout(function go() {
        if (document.hidden) {
            document.addEventListener('visibilitychange', go, { once: true })
            return
        }
        if (got[what] === 'ok') return
        retry(what)
    }, backoff(n))
}
