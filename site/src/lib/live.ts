// An agent's marks drawn again after its state changed. The approved design's code
// (site/test/reference/view.html), as a module.

import { mark } from './marks'
import { NS } from './dom'

export function rebuild(a?: any) {
    const g = a.inner
    ;[...g.querySelectorAll('circle.b,.mono,.ring,.badge')].forEach((n?: any) => n.remove())
    g.classList.remove('gone')
    const tmp = document.createElementNS(NS, 'g')
    mark(tmp, a.s, a)
    if (tmp.classList.contains('gone')) g.classList.add('gone')
    ;[...tmp.childNodes].forEach((n?: any) => g.insertBefore(n, a.lbl))
    if (a.beat) a.g.style.setProperty('--beat', a.beat + 's')
}
