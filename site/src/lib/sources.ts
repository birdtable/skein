// The only module the page asks for data through (check-layers L-1, L-3, L-14): the server's
// contract over HTTP, or, with ?demo=1, the example data made in the page, which answers the
// same calls in the same shapes.

import type {
    Activity,
    AgentDetail,
    Capacity,
    Change,
    Home,
    Registry,
    Samples,
    Snapshot,
    Timeline,
} from './types'
import { http } from './source/http'
import { demo } from './source/demo'
import type { Hooks } from './source/demo-world'

export interface Source {
    demo: boolean
    /** The source's clock, in epoch milliseconds. */
    now(): number
    home(): Promise<Home>
    /** The projects' names, from the registry alone: in at once, where home() reads them all. */
    registry(): Promise<Registry>
    snapshot(at: number | null): Promise<Snapshot>
    timeline(): Promise<Timeline>
    activity(from: number, to: number): Promise<Activity>
    samples(from: number, to: number, points: number): Promise<Samples>
    agent(name: string, from: number, to: number): Promise<AgentDetail>
    capacity(profile: string): Promise<Capacity>
    /** Calls back with each Change; null when the stream came back after a break, so
     *  everything is read again. */
    events(cb: (c: Change | null) => void, status: (s: string) => void): () => void
}

/** The page's source: the server under root, or the example data for project. */
export const open = (
    root: string,
    project: string,
    query: URLSearchParams | null,
    hooks: Hooks,
): Source => (query ? demo(project, query, hooks) : http(root, project))
