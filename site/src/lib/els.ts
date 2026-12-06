// The page's fixed elements, which the components always render (src/components), and the
// device's settings the design reads (site/test/reference/view.html, "page plumbing").

import { $ as byId, lessMotion, narrow as isNarrow, readStored, writeStored } from './dom'

/** An element by id, or null, untyped, as the design's code reads it ($ in the reference). */
export const $ = (id: string): any => document.getElementById(id)
export const world = byId('world')
export const canvas = $('canvas')
export const panel = $('panel')
export const ihead = $('ihead')
export const ibody = $('ibody')
export const band = $('band')
export const trackEl = $('track')
export const detail = $('detail')
export const rangeEl = $('range')
export const brushEl = $('brush')
export const playBtn = $('play')
export const narrow = isNarrow
export const reduced = lessMotion
export const store = { get: readStored, set: writeStored }
