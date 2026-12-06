// A box's rows (v15): how wide each box of a row is, where its birds stand, and its "not
// running" lines.

export const GAPW = 40
// the lines of a box's agents that aren't running, 13 px text, this far apart
export const OFFLH = 17
// a bird's place on its row: a short name's width, and a long one close in on two lines
export const SLOT = 118
// a box is as wide as what it draws (v16.4): its members side by side in one row, and never
// narrower than two places, the room its lead's name and its title take
export const boxW = (mem: number) => Math.max(2, mem) * SLOT + 24
// x of the j-th of n in rows of per, each row centred on cx
export const rowX = (cx: number, j: number, n: number, per: number) =>
    cx + ((j % per) - (Math.min(per, n - Math.floor(j / per) * per) - 1) / 2) * SLOT
