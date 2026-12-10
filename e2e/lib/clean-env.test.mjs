// A journey's skein child takes nothing of the run that started it: an agent's SKEIN_AGENT would have
// `skein engine web` refuse the run as a person's command, so it runs with nothing unset by hand.
//   node --test lib/clean-env.test.mjs

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cleanEnv } from './clean-env.mjs'

test('an agent session reaches the child with no SKEIN_ or GIT_ variable', () => {
    const got = cleanEnv({ SKEIN_AGENT: 'builder', SKEIN_PROJECT: 'acme', GIT_DIR: '/x', HOME: '/h', PATH: '/bin' })
    assert.deepEqual(got, { HOME: '/h', PATH: '/bin' })
})

test('the run keeps what it sets itself', () => {
    const got = { ...cleanEnv({ SKEIN_AGENT: 'builder' }), SKEIN_CLAUDE: '/fake' }
    assert.deepEqual(got, { SKEIN_CLAUDE: '/fake' })
})

test('every runner that starts skein engine web takes its env through cleanEnv', async () => {
    const { readFileSync } = await import('node:fs')
    for (const f of ['lib/view-run.mjs', 'lib/stand-in.mjs', 'page/machine.mjs']) {
        const src = readFileSync(new URL(`../${f}`, import.meta.url), 'utf8')
        assert.match(src, /\.\.\.cleanEnv\(\)/, `${f} spreads cleanEnv()`)
        assert.doesNotMatch(src, /\.\.\.process\.env/, `${f} hands the child process.env whole`)
    }
})
