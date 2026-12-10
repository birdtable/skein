// The samples the view's process panel reads (internal/app/query/shape/api.go), apart from the
// rest of the contract to keep types.ts under its line.
import type { Process, Time, Unread } from './types'

export interface Samples {
    schema: number
    project: string
    points: Time[]
    agents: AgentSamples[]
    unread: Unread[]
}
export interface AgentSamples {
    agent: string
    samples: Sample[]
}
export interface Sample {
    cpuPct: number | null
    bytes: number | null
    processes: number | null
    tree: Process[]
}
