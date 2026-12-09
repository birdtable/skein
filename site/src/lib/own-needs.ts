// A project's own needs: the snapshot's Needs-you items that name no agent, such as the notices
// to you that do not get through, which the server decides (spec.FailingOf) and words. A past
// moment's snapshot never holds one. Each is drawn as the server says it and opens nothing.

/** One of the overview's needs, in the design's form. */
export interface OwnNeed {
    k: 'attn'
    s: 'waiting'
    b: string
    t: string
}

/** The project's own needs in snap, the server's headline over its what. */
export function ownNeeds(
    snap: { needsYou?: { agent?: string; headline?: string; what?: string }[] } | null,
): OwnNeed[] {
    return (snap?.needsYou ?? [])
        .filter((n) => !n.agent)
        .map((n) => ({ k: 'attn', s: 'waiting', b: n.headline || n.what || '', t: n.what || '' }))
}
