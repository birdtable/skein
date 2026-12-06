// One run at a time, for what a stream of events asks to do again (#153): an event while a run
// is out is taken up once after it, at least gap after it began, and nothing runs while hidden()
// says so. The newest event stands for those it replaced, since each only names what to read.

export interface Serial<T> {
    /** An event: run with it now, or once the run out and the gap are over. */
    ask(v: T): void
    /** Runs what waits, if anything does and nothing stops it: call it when the tab is shown. */
    kick(): void
}

export function serial<T>(
    run: (v: T) => Promise<void>,
    gap: () => number,
    hidden: () => boolean,
    now: () => number = Date.now,
): Serial<T> {
    let busy = false,
        last = -Infinity,
        next: { v: T } | null = null
    const kick = (): void => {
        if (busy || !next || hidden()) return
        const wait = gap() - (now() - last)
        if (wait > 0) {
            busy = true
            setTimeout(() => {
                busy = false
                kick()
            }, wait)
            return
        }
        const { v } = next
        next = null
        busy = true
        last = now()
        void run(v)
            .catch(() => {})
            .finally(() => {
                busy = false
                kick()
            })
    }
    return {
        ask(v) {
            next = { v }
            kick()
        },
        kick,
    }
}
