// The server's contract over HTTP (internal/app/query/shape routes), every one under api/v1/. Every
// URL is relative to the page's root, so the page works under any prefix tailscale serve puts
// in front of it. /api/v1/events only names the shape to read again: a missed event costs a
// refresh, and a stream that comes back after a break reads everything again.

import type { Source } from '../sources'
import type { Change } from '../types'

const iso = (m: number): string => new Date(m).toISOString()

/** Where the contract's routes are, relative to the page's root (api.Prefix). */
export const V1 = 'api/v1/'

export function http(root: string, project: string): Source {
    const url = (p: string, q?: Record<string, string | null>): URL => {
        const u = new URL(root + p, location.href)
        for (const [k, v] of Object.entries(q ?? {})) if (v != null) u.searchParams.set(k, v)
        return u
    }
    // One request per URL in flight: a second ask while one is out shares its answer. A route
    // the server answered is not its contract's is not asked again, since it never will be
    // until the server is a new one, and the page loads again with it.
    const flying = new Map<string, Promise<unknown>>()
    const unserved = new Map<string, Error>()
    const get = <T>(p: string, q?: Record<string, string | null>): Promise<T> => {
        const no = unserved.get(p)
        if (no) return Promise.reject(no)
        const u = url(p, q)
        const k = u.href
        const was = flying.get(k)
        if (was) return was as Promise<T>
        const go = ask<T>(u).catch((e: unknown) => {
            if (
                e instanceof Error &&
                /^404\b[^]*not a route of the view's contract/.test(e.message)
            )
                unserved.set(p, e)
            throw e
        })
        flying.set(k, go)
        const off = (): void => void flying.delete(k)
        go.then(off, off)
        return go
    }
    const ask = async <T>(u: URL): Promise<T> => {
        const r = await fetch(u, {
            headers: { Accept: 'application/json' },
            cache: 'no-store',
            credentials: 'same-origin',
        })
        if (!r.ok) {
            // the contract's Error carries its message; anything else is shown as it came
            const t = (await r.text().catch(() => '')).trim()
            let msg = t.slice(0, 160)
            try {
                const e = JSON.parse(t) as { error?: unknown }
                if (typeof e.error === 'string') msg = e.error
            } catch {
                /* not the contract's Error */
            }
            throw new Error(`${r.status} ${r.statusText}${msg ? ': ' + msg : ''}`)
        }
        return (await r.json()) as T
    }
    const P = (): string => `${V1}p/${encodeURIComponent(project)}/`
    return {
        demo: false,
        now: () => Date.now(),
        home: () => get(V1 + 'projects'),
        registry: () => get(V1 + 'registry'),
        snapshot: (at) => get(P() + 'snapshot', { at: at == null ? null : iso(at) }),
        timeline: () => get(P() + 'timeline'),
        activity: (from, to) => get(P() + 'activity', { from: iso(from), to: iso(to) }),
        samples: (from, to, points) =>
            get(P() + 'samples', { from: iso(from), to: iso(to), points: String(points) }),
        agent: (name, from, to) =>
            get(P() + 'agents/' + encodeURIComponent(name), { from: iso(from), to: iso(to) }),
        capacity: (profile) => get(V1 + 'capacity', { profile: profile || null }),
        // On an error the stream is closed and opened again after 1 s, then 2, 4 … 30 s,
        // with a little jitter, so a server that is down is not asked every second.
        events(cb, status) {
            let es: EventSource | null = null
            let delay = 1000
            let timer: ReturnType<typeof setTimeout> | undefined
            let stopped = false
            let failed = false
            const connect = (): void => {
                es = new EventSource(url(V1 + 'events'))
                es.addEventListener('open', () => {
                    delay = 1000
                    status('live')
                    if (failed) cb(null)
                    failed = false
                })
                es.addEventListener('change', (e) => {
                    let c: Change
                    try {
                        c = JSON.parse((e as MessageEvent<string>).data) as Change
                    } catch {
                        return
                    }
                    cb(c)
                })
                es.onerror = () => {
                    es?.close()
                    failed = true
                    status('reconnecting')
                    if (stopped) return
                    timer = setTimeout(connect, delay + Math.random() * delay * 0.3)
                    delay = Math.min(30000, delay * 2)
                }
            }
            connect()
            return () => {
                stopped = true
                clearTimeout(timer)
                es?.close()
            }
        },
    }
}
