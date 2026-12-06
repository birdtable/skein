// The one way the page writes a byte count, a percent and a duration that a reader handed it,
// and the dash where the reader handed none (R5). Pure, so node --test runs it.

import { DAY } from './time'

const trim = (n: number, d: number): string => {
    const s = n.toFixed(d)
    return s.includes('.') ? s.replace(/\.?0+$/, '') : s
}
/** Bytes as KB, MB or GB: at most one decimal, never more digits than that. */
export function fmtBytes(b: number): string {
    const a = Math.abs(b)
    if (a >= 1 << 30) return `${trim(b / (1 << 30), 1)} GB`
    if (a >= 1 << 20) return `${Math.round(b / (1 << 20))} MB`
    if (a >= 1 << 10) return `${Math.round(b / (1 << 10))} KB`
    return `${Math.round(b)} B`
}
/** A percent, whole. */
export const fmtPct = (p: number): string => `${Math.round(p)}%`
/** Minutes as min, h or d, at most one decimal. */
export const fmtMin = (w: number): string =>
    w >= DAY ? `${trim(w / DAY, 1)} d` : w >= 60 ? `${trim(w / 60, 1)} h` : `${Math.round(w)} min`
