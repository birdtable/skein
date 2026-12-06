// The page's first paint while it reads: every region in the boxes it will have, with shimmer
// where its values go, and nothing of the example data (no project name, phase or mock-up
// line). The approved design's painter (site/test/reference/view.html, ?slow=1) as a module;
// make parity holds the two to the same picture. Each region keeps its skeleton until its own
// answer is in (regions.ts); the page drawn over it keeps the same boxes, so nothing moves.

import { $, narrow, put } from './dom'
import { markup } from './html'
import { bar, graphSkeleton, skeleton } from './skeleton'
import { V } from './state'

/** Paints the skeleton of the page: the home's, or a project's. */
export function paintSkeleton(home: boolean): void {
    const b = document.body
    b.dataset['sk'] = '1'
    b.setAttribute('aria-busy', 'true')
    put($('projname'), bar(96))
    put($('phase'), bar(56))
    put($('sum1'), bar(64))
    put($('sum2'), markup``)
    put($('crumbs'), bar(80))
    $('track').classList.add('sk-track')
    const panel = $('panel')
    if (home) {
        b.classList.add('home')
        b.classList.remove('panel-open')
        $('graph').hidden = true
        $('list').hidden = true
        $('home').hidden = false
        panel.hidden = true
        put($('home'), skeleton('home'))
        return
    }
    // the four team boxes across the canvas's width, as the first view fits its zones
    const cr = $('canvas').getBoundingClientRect()
    $('canvas').setAttribute(
        'viewBox',
        `120 -20 2288 ${((2288 * cr.height) / (cr.width || 1)).toFixed(1)}`,
    )
    put($('world'), graphSkeleton())
    // the view the page will open in: the graph, or the list (a table, or cards on a phone)
    const list = V.view === 'list'
    b.classList.toggle('view-list', list)
    $('graph').hidden = list
    $('list').hidden = !list
    document
        .querySelectorAll<HTMLElement>('[data-view]')
        .forEach((x) => x.setAttribute('aria-pressed', String(x.dataset['view'] === V.view)))
    put($('list'), skeleton(innerWidth >= 700 ? 'list' : 'cards'))
    panel.hidden = false
    b.classList.add('panel-open')
    put($('ihead'), skeleton('ihead'))
    put($('ibody'), skeleton('ibody'))
    // the sheet at peek, as tall as its head, measured again as the head's fonts come in
    const peek = (): void => {
        if (!narrow() || b.dataset['sk'] !== '1') return
        const h = $('handle').offsetHeight + $('ihead').offsetHeight
        panel.dataset['snap'] = 'peek'
        panel.style.height = h + 'px'
        document.documentElement.style.setProperty('--sheet-h', h + 'px')
        b.classList.add('sheet-low')
    }
    peek()
    new ResizeObserver(peek).observe($('ihead'))
}

/** The page is read: the skeleton's marks come off what was drawn over it. */
export function painted(): void {
    delete document.body.dataset['sk']
    document.body.removeAttribute('aria-busy')
}
