// What the person chose to look at, and where the page is: one object every module reads and
// writes, holding what the approved design keeps in its own variables, under the same names
// (site/test/reference/view.html), so each module reads as the design's code does.

import { readStored } from './dom'
import { NOWM } from './time'

const meta = (n: string): string =>
    document.querySelector<HTMLMetaElement>(`meta[name="${n}"]`)?.content ?? ''
// The server fills these per page (internal/surfaces/view/web); a page opened from astro dev has the marks.
const filled = (v: string): string | null => (v.startsWith('{{') ? null : v)
const query = new URLSearchParams(location.search)

/** A box in world units. */
export interface Box {
    x: number
    y: number
    w: number
    h: number
}

/** The window lengths the presets offer, in minutes; 'custom' is added by a drag. */
export const WINDEF: Record<string, [any, string]> = {
    '30m': [30, '30 min'],
    '1h': [60, '1 h'],
    '4h': [240, '4 h'],
    today: [null, 'today'],
    '24h': [1440, '24 h'],
    '7d': [7 * 1440, '7 d'],
    '30d': [30 * 1440, '30 d'],
}

export const V = {
    // where: the page's root, relative so a prefix in front of it holds, and its project ('' is the home)
    root: filled(meta('skein-root')) ?? './',
    project: filled(meta('skein-project')) ?? query.get('project') ?? '',
    demo: query.get('demo') === '1',
    query,
    // time: replay, its moment T, the window, and the span the detail track shows
    past: false,
    scrubM: NOWM,
    WINK: '1h',
    DS: NOWM - 240,
    DE: NOWM,
    // the graph: its layout, the view box and the level of detail
    NCOL: 5,
    // on a desktop, v15: not-running agents are a note in their box, not birds
    // the canvas width a desktop layout fills, set by the fit (zoom.ts)
    PADX: 184,
    SPINE: 40,
    OPX: 0,
    OPY: 40,
    BOX: { x: 0, y: 0, w: 100, h: 100 } as Box,
    // the graph's own elements, made by build.ts
    OUTZ: null as any,
    edgeEls: {} as Record<string, any>,
    ROUTE: {} as Record<string, any>,
    trafficLayer: null as any,
    dotLayer: null as any,
    focusLayer: null as any,
    vb: { x: 0, y: 0, w: 2000, h: 1000 } as Box,
    ppu: 0.5,
    LOD: 'overview',
    // the board's width at Fit, in its own units: the levels of detail are zoom relative to it
    FITW: 1,
    S: 1,
    BEST: null as [number, number] | null,
    userMoved: false,
    fitted: false,
    showMsgs: false,
    // focus
    FOCUS: null as string | null,
    PREVIEW: null as string | null,
    withTeam: false,
    // the panel
    panelOpen: readStored('skein-view.panel') !== 'closed',
    mode: 'overview',
    selected: null as string | null,
    tab: 'now',
    snap: 'peek',
    sheetH: 0,
    lastKey: '',
    panelHover: false,
    panelPress: false,
    lastPanelTouch: 0,
    listPress: false,
    sd: null as any,
    // the list
    view: readStored('skein-view.view') || (innerWidth < 700 ? 'list' : 'graph'),
    lastHover: null as string | null,
    // popovers
    openPop: null as string | null,
    popAnchor: null as Element | null,
    // the track: a drag of the range or of the brush
    rdrag: null as any,
    bdrag: null as any,
    // the home's planner
    profile: 'mini64',
    customGB: 48,
    // the source's state: live, reconnecting, or the error of the last read
    link: 'reading',
}

/** The state filter: the states shown, or every state when empty. */
export const filter = new Set<string>()

/** The chat's own state. */
export const chat = {
    sub: 'list',
    key: null as string | null,
    agent: '',
    team: '',
    focus: null as number | null,
    all: false,
    open: new Set<number>(),
    order: null as string[] | null,
    orderAt: 0,
}

/** The table's own state. */
export const T = {
    sort: null as string | null,
    dir: 1,
    group: 'team',
    team: '',
    q: '',
    collapsed: new Set<string>(),
    subsOpen: new Set<string>(),
    focus: null as string | null,
    relOnly: false,
}

/** What each request has come to: 'pending', 'slow' after 10 s, 'ok', or the error it failed
 *  with. A region draws its skeleton, its note or its values from it (skeleton.ts). */
export const got: Record<string, string> = {}
/** The request each region waits for, as the page names it to a person. */
export const ASKS: Record<string, string> = {
    home: 'api/v1/projects',
    registry: 'api/v1/registry',
    capacity: 'api/v1/capacity',
    snapshot: 'the snapshot (api/v1/p/…/snapshot)',
    timeline: 'the timeline (api/v1/p/…/timeline)',
    msgs: 'the messages (api/v1/p/…/activity)',
    window: "the window's samples (api/v1/p/…/samples)",
}
