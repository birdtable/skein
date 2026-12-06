// The panel's overview. The approved design's code (site/test/reference/view.html), as a module.

import { PROJ } from './world'
import { phaseWord } from './header'
import { LOGO, needsTitle } from './common'
import { markup } from './html'
import { V } from './state'
import { clock, mwhen } from './time'
import { closeBtn } from './agent-parts'
import { DISC, feedHTML, filterHTML, needPills, winCountsHTML, winResHTML } from './overview'
import { needsHTML, pulseHTML, teamsHTML } from './needs'
import { fleetBgHTML, outsideHTML } from './bg'
import { winText } from './win'

// with nothing that needs you, the block is not drawn: the header's pill says it (the designer)
const needsBlock = () => {
    const n = needsHTML()
    return n ? markup`<div class="blk" id="needs"><h3>${needsTitle()}</h3>${n}</div>` : ''
}

export function overviewHTML() {
    const ph = phaseWord()
    const head = markup`<div class="ititle"><span class="ic">${LOGO}</span><div class="tt"><h2>Overview</h2><span class="st" data-css="color:var(--muted)">${PROJ} fleet · ${ph} · ${V.past ? 'as at ' + mwhen(V.scrubM) : clock() + ' live'}</span></div>${closeBtn}</div>${needPills()}`
    const body = markup`<div class="isec">
      ${needsBlock()}
      ${outsideHTML()}
      <p class="note">${winText()}</p>
      <div class="blk"><h3>Teams</h3>${teamsHTML()}</div>
      ${pulseHTML()}
      ${winCountsHTML()}
      ${winResHTML()}
      ${fleetBgHTML()}
      ${feedHTML()}
      <div class="blk"><h3>Show agents in a state</h3>${filterHTML()}</div>
      ${
          // live, the List's foot says it in one line: the note is not said twice
          V.demo ? DISC() : ''
      }</div>`
    return [head, body]
}
