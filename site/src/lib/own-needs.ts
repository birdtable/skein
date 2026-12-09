// A project's own needs: what the snapshot says of the project itself and names no agent. The
// notices to you that do not get through are its Needs-you items with no agent, which the server
// decides (spec.FailingOf) and words; while those rows can't be read, its Unread list holds
// "notices to you" and why, which is said in the item's place, never as silence. A past moment's
// snapshot holds neither. Each opens nothing, so it is drawn as a row, not a button.

/** One of the overview's needs, in the design's form; unread is the reason a read failed. */
export interface OwnNeed {
    k: 'attn'
    s: 'waiting' | 'unknown'
    b: string
    t: string
    own: true
    unread?: string
}

interface Snap {
    needsYou?: { agent?: string; kind?: string; headline?: string; what?: string }[]
    unread?: { what?: string; why?: string }[]
}

/** The project's own needs in snap: the server's headline over its what, and the notices to you
 *  that could not be read, with why. */
export function ownNeeds(snap: Snap | null): OwnNeed[] {
    const out: OwnNeed[] = (snap?.needsYou ?? [])
        .filter((n) => !n.agent)
        .map((n) => ({
            k: 'attn',
            s: 'waiting',
            b: n.headline || n.what || '',
            t: n.what || '',
            own: true,
        }))
    for (const u of snap?.unread ?? [])
        if (u.what === 'notices to you')
            out.push({
                k: 'attn',
                s: 'unknown',
                b: 'Whether notices reach you is unread',
                t: u.why || 'nothing read this',
                own: true,
                unread: u.why || 'nothing read this',
            })
    return out
}

/** One of the snapshot's stalled slots, held by an agent: the row opens the holder. */
export interface StalledNeed {
    agent: string
    b: string
    t: string
}

/** The snapshot's stalled slots, each held by one of the project's agents, with the agent's name
 *  before the server's headline, as "<agent> is waiting on you" is drawn (#396). A holder is
 *  usually working or idle, so the waiting agents never include it. */
export function stalledNeeds(snap: Snap | null): StalledNeed[] {
    return (snap?.needsYou ?? [])
        .filter((n) => n.kind === 'stalled' && n.agent)
        .map((n) => ({
            agent: n.agent ?? '',
            b: `${n.agent}'s ${n.headline ?? ''}`,
            t: n.what ?? '',
        }))
}
