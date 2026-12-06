// Why a queued agent waits, in the List's few words (spec #list-group, the designer, #271): the
// guard's reason as the plan logged it, "team platform's share 1 of cap 4 is 1, and 1 run", reads
// "platform's share, 1 of 1". Pure, so a unit test holds every guard's form (site/test).

const WAITS: [RegExp, string][] = [
    [/team (\S+)'s share [\d.]+ of cap \d+ is (\d+), and (\d+) run/, "$1's share, $3 of $2"],
    [/^(\S+) has (\d+) of its share of (\d+) in use/, "$1's share, $2 of $3"],
    [/^cap (\d+) reached \((\d+) running\)/, 'the cap, $2 of $1'],
    [/^the cap: (\d+) of (\d+) running/, 'the cap, $1 of $2'],
    [/^kind (\S+) runs (\d+) of its max (\d+)/, "$1's max, $2 of $3"],
    [/^machine cap (\d+) reached/, "the machine's cap of $1"],
    [/^behind (\S+), which does not fit yet/, 'behind $1'],
    [/^phase (\S+)(?: \([^)]*\))? allows no \S+/, 'phase $1'],
    [/^memory: \S+ \S+ short of the \S+ \S+ floor \((\S+ \S+) available/, 'memory, $1 free'],
    [/^memory: pressure is ([^\s,]+)/, 'memory pressure, $1'],
    [/^memory: swap in use is ([\d.]+ [KMG]B)/, 'swap, $1 in use'],
]
/** A queued agent's reason in few words; one none of these knows is said as it is. */
export function waitWords(q?: string): string {
    const r = (q ?? '').replace(/^(queued|waiting for room): /, '')
    const w = WAITS.find(([re]) => re.test(r))
    return w ? (r.match(w[0])?.[0] ?? r).replace(w[0], w[1]) : r || 'no room yet'
}
