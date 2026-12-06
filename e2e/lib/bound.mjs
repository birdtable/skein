// A browser that stops answering held parity's heavy-test slot for 72 minutes at 0% CPU, four
// jobs queued behind it, until a person found it: Playwright bounds no newContext,
// newPage or context close of its own. Each such call takes a bound here. Past it the case is
// unread, never passed; its engine's browser is launched again, once however many cases it
// stalled; and the run goes on, to fail at its end naming every case it did not read.

/** How long a context or page may take to open or close: seconds at any load seen. */
export const BOUND = 30_000

/** A call that did not answer within its bound. */
export class Unanswered extends Error {}

/** p, or Unanswered once ms pass without its answer. */
export function within(p, ms, what) {
    let t
    const late = new Promise((_, no) => {
        t = setTimeout(() => no(new Unanswered(`${what} did not answer in ${ms / 1000} s`)), ms)
    })
    return Promise.race([p, late]).finally(() => clearTimeout(t))
}

/** Each engine's browser, launched on first use and again when one stops answering. A case
 *  holds the generation it ran on, so the cases one stall cuts off replace it once. */
export function engines(launch, ms = BOUND) {
    const now = new Map()
    const gens = new Map()
    const get = async (name) => {
        if (!now.has(name)) now.set(name, launch(name)), gens.set(name, 0)
        const gen = gens.get(name)
        return { browser: await now.get(name), gen }
    }
    const gen = (name) => gens.get(name)
    // the stale browser is told to close, and not waited on: a browser that stopped answering
    // may never answer that either
    const replace = (name, stale) => {
        if (stale !== gens.get(name)) return
        const old = now.get(name)
        gens.set(name, stale + 1)
        now.set(name, launch(name))
        old.then((b) => within(b.close(), ms, `${name}'s close`)).catch(() => {})
    }
    const close = () => Promise.all([...now.entries()].map(([n, b]) => b.then((x) => within(x.close(), ms, `${n}'s close`)).catch(() => {})))
    return { get, gen, replace, close }
}

/** Runs one case on its engine's browser. A call past its bound, or one the browser's
 *  relaunch cut off, makes the case unread, with why, and replaces the browser; any other
 *  failure is the case's own, and is thrown. */
export async function guarded(c, eng, run, unread) {
    const { browser, gen } = await eng.get(c.engine)
    try {
        await run(browser)
    } catch (e) {
        const cut = gen !== eng.gen(c.engine)
        if (!(e instanceof Unanswered) && !cut) throw e
        unread.push({ case: c.tag, why: cut && !(e instanceof Unanswered) ? `its browser was launched again under it (${e.message})` : e.message })
        eng.replace(c.engine, gen)
    }
}
