// The view's data contract, as the page reads it: internal/app/query/shape/api.go, field for field,
// written from it. A number nobody read is null, never 0; test/contract.test.mjs
// holds the example data to the golden files in internal/app/query/shape/testdata.

export type Source = string
export type Time = string // RFC 3339
export interface Health {
    name: string
    version: string
    schema: number
}
export interface Unread {
    what: string
    source: Source
    why: string
}
/** /api/v1/registry: the projects the registry names, from that one file alone. */
export interface Registry {
    schema: number
    projects: Registered[]
    machine: Layout
    /** The registry itself, when the Engine that keeps it does not answer. */
    unread?: Unread[]
}
/** The home's strip before its figures are read: the cards it draws. */
export interface Layout {
    cap: number | null
    config: 'read' | 'none' | 'unread'
    configFile: string
    memory: boolean
    cpu: boolean
    accounts: string[]
}
export interface Registered {
    name: string
    path: string
    status: string
}
export interface Home {
    schema: number
    at: Time
    machine: Machine
    accounts: Account[]
    switchPct: number | null
    projects: ProjectSummary[]
    needsYou: NeedsYou[]
    unread: Unread[]
}
export interface ProjectSummary {
    name: string
    path: string
    status: string
    phase: Phase | null
    running: number
    total: number
    needsYou: number
    failed: number
    heartbeat: number | null
    tokensToday: number | null
    lastActivity: Time | null
    accounts: string[]
    resources: Usage | null
    working: number | null
    turns: number[]
}
export interface Phase {
    name: string
    since: Time | null
    source: Source
    /** set when the latest read failed: the last good read's time */
    read_at?: Time
}
export interface Machine {
    running: number
    cap: number | null
    /** machine.toml as read: read, none (skein takes its defaults) or unread. */
    config: 'read' | 'none' | 'unread'
    /** where machine.toml is, or would be, from ~ */
    configFile: string
    pressure: string
    ramBytes: number
    cores: number
    usedBytes: number | null
    swapBytes: number | null
    cpuPct: number | null
    rest: Usage | null
    cpuSeries: number[]
    /** held heavy-job slots whose holder could not be read: no Needs you item, only this */
    unreadSlots: UnreadSlot[]
    source: Source
}
export interface UnreadSlot {
    queue: string
    slot: number
    why: string
}
export interface Account {
    name: string
    sessionPct: number | null
    weekPct: number | null
    sessionReset: Time | null
    weekReset: Time | null
    readAt: Time | null
    active: boolean
    source: Source
}
export interface NeedsYou {
    project: string
    agent?: string
    kind: string
    since: Time | null
    what: string
    headline: string
    title: string
    dirty?: number | null
    unpushed?: number | null
}
export interface Snapshot {
    schema: number
    project: string
    at: Time
    live: boolean
    sources: Source[]
    phase: Phase | null
    teams: Team[]
    agents: Agent[]
    outside: Outside[]
    needsYou: NeedsYou[]
    events: Event[]
    mcp: MCPServer[]
    usage: Usage | null
    unread: Unread[]
}
export interface Team {
    name: string
    lead?: string
    share: number
}
export interface Agent {
    name: string
    title: string | null
    role: string
    team?: string
    reportsTo: string
    kind: string
    spawner?: string
    parent?: string
    state: string
    why?: string
    stateSource: Source | null // the reader that said the state: hook, list, record; null: no session
    since: Time | null
    desired?: string
    /** True while an account's limit holds the agent's start back (the Accounts dot). */
    heldByLimit?: boolean
    annotate?: string[]
    responsibility: string | null
    assignment: Assignment | null
    task: string | null
    model?: string
    effort?: string
    account: string | null
    home: string | null
    context: Context | null
    heartbeat: number | null
    doing: Doing | null
    /** The newest call while none is in flight, for "last: Bash 4 min ago". */
    last?: Doing | null
    open: Open
    usage: Usage | null
    git: Worktree | null
    config: ConfigDrift | null
    background: BackgroundCount | null
    work: Background[]
    readOnly: boolean
    session: string | null
    stopsBy: Time | null
    turns: number[]
    today: TokenCount | null
    annotations: Annotation[]
    card: RoleCard | null
    ports: Port[]
    diskBytes: number | null
    netKBps: number | null
}
export interface Annotation {
    kind: string
    short: string
    text: string
    from: Time
    to: Time | null
}
export interface RoleCard {
    name: string
    url: string | null
    owns: string | null
}
export interface Port {
    port: string
    what: string
}
export interface ConfigDrift {
    started: string
    now: string
    changed: boolean
    fields: string[]
    unread?: string
}
export interface Worktree {
    path: string
    branch: string
    dirty: number | null
    unpushed: number | null
    source: Source
}
export interface BackgroundCount {
    shells: number
    monitors: number
    workflows: number
    subagents: number
    source: Source
}
export interface Assignment {
    ticket: string
    by: string
    at: Time
    via: string
    branch?: string
    other: string | null
    source: Source
}
export interface Context {
    used: number | null
    limit: number
    compactions: number | null
    source: Source
}
export interface Doing {
    tool: string
    target?: string
    summary: string | null
    since: Time
    source: Source
}
export interface Open {
    remoteControl: string | null
    claude: string | null
    superset: string | null
}
export interface Outside {
    label: string
    project?: string
    agent?: string
    state: string
    description: string
    dir: string | null
    session: string | null
}
export interface Event {
    at: Time
    agent?: string
    kind: string
    what: string
    source: Source
}
export interface AgentDetail {
    schema: number
    project: string
    from: Time
    to: Time
    agent: Agent
    steps: Step[]
    lifecycle: Event[]
    tokens: Tokens
    leftOff: NowLine | null
    messages: Message[]
    mcp: MCPServer[]
    background: Background[]
    process: Process[]
    unread: Unread[]
}
export interface Step {
    at: Time
    tool: string
    target?: string
    ok: boolean | null
    millis: number | null
}
export interface Tokens {
    window: TokenCount | null
    today: TokenCount | null
    buckets: TokenBucket[]
    source: Source
}
export interface TokenCount {
    input: number
    output: number
    cacheRead: number
    cacheWrite: number
}
export interface TokenBucket {
    start: Time
    tokens: TokenCount
}
export interface NowLine {
    text: string
    at: Time
    source: Source
}
export interface Message {
    at: Time
    from: string
    to: string
    text: string | null
    summary: string | null
    provenance: string
    /** an end is the project's agent only by a session ref's name */
    inferred?: boolean
    delivered: boolean | null
    sideways: boolean
    outside: boolean
    cost: number | null
}
export interface MCPServer {
    server: string
    source?: string
    tools: MCPTool[]
    calls: number
    errors: number
    last: Time
}
export interface MCPTool {
    tool: string
    calls: number
    errors: number
    last: Time
}
export interface Background {
    kind: string
    what: string
    status: string
    start: Time
    end: Time | null
    tokens: number | null
    type?: string
    step?: string
}
export interface Process {
    pid: number
    name: string
    kind: string
    bytes: number | null
    rss: number | null
    cpuPct: number | null
    children: number | null
}
export interface Usage {
    memMean: number | null
    memP95: number | null
    memPeak: number | null
    cpuMean: number | null
    cpuP95: number | null
    samples: number
    thin: boolean
    source: Source
}
export interface History {
    schema: number
    project: string
    from: Time
    to: Time
    bucket: string
    buckets: Bucket[]
    events: Event[]
    range: Range
    unread: Unread[]
}
export interface Range {
    spool: Time | null
    transcript: Time | null
}
export interface Bucket {
    start: Time
    sources: Source[]
    states: Record<string, number>
    messages: number
    turns: number
    tokens: TokenCount | null
    usage: Usage | null
}
export interface Relations {
    schema: number
    agent: string
    from: Time
    to: Time
    chain: string[]
    reports: string[]
    spawned: string[]
    messaged: string[]
}
export interface Capacity {
    schema: number
    profile: Profile
    profiles: ProfileChoice[]
    usableBytes: number
    roles: RoleCost[]
    binds: string
    cap: number | null
    fits: RoleCount[]
    duplicates: Duplicate[]
    unread: Unread[]
}
export interface ProfileChoice {
    name: string
    title: string
    ramBytes: number | null
}
export interface Duplicate {
    server: string
    count: number
    bytes: number | null
    saveBytes: number | null
}
export interface Profile {
    name: string
    ramBytes: number
    cores: number
    reserveBytes: number
    headroom: number
    swap: string
}
export interface RoleCost {
    role: string
    agents: number
    usage: Usage
}
export interface RoleCount {
    role: string
    count: number
}
export interface Error {
    schema: number
    error: string
}
export interface Activity {
    schema: number
    project: string
    from: Time
    to: Time
    messages: Message[]
    agents: AgentActivity[]
    unread: Unread[]
}
export interface AgentActivity {
    agent: string
    tokens: TokenCount | null
    mcp: MCPServer[]
}
export interface Change {
    schema: number
    project: string
    at: Time
    what: string
    agent?: string
    note?: string
}
export interface Timeline {
    schema: number
    project: string
    from: Time
    to: Time
    agents: AgentTimeline[]
    events: Event[]
    pauses: Span[]
    gaps: Span[]
    unread: Unread[]
}
export interface AgentTimeline {
    agent: Agent
    states: Transition[]
    context: Reading[]
}
export interface Transition {
    at: Time
    state: string | null
    why?: string
}
export interface Reading {
    at: Time
    value: number | null
}
export interface Span {
    from: Time
    to: Time
    what: string
}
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
