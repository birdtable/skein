// scripts/view-run's servers: skein engine web (Skein Web) built from this tree, reading the tests' fixture home
// through the tests' stand-in claude, never the machine's, with a state folder of its own, so
// the machine's index and ledger are never opened, and the reference's static server
// (parity/serve.mjs), each on a free port of its own, picked again when it could not have it.
// Then the script, against both, and both stop when it does.
//
//   node lib/view-run.mjs <script> [args]
//
// SKEIN_VIEW_RUN_PORT names the view's port, and the reference takes the next, as before.

import { spawn } from 'node:child_process'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv } from './clean-env.mjs'
import { fakeClaude } from './fake-claude.mjs'
import { onFreePort, serve } from './free-port.mjs'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..')
const [script, ...args] = process.argv.slice(2)
const fixed = process.env['SKEIN_VIEW_RUN_PORT']
const at = (offset) => (fixed ? { tries: 1, pick: async () => +fixed + offset } : {})
const fail = (e) => {
    console.error(`view-run: ${e.message}`)
    process.exit(1)
}
const answers = (url) => async () => (await fetch(url)).ok

const state = mkdtempSync(join(tmpdir(), 'skein-view-run-'))
process.on('exit', () => rmSync(state, { recursive: true, force: true }))
const env = {
    ...cleanEnv(),
    SKEIN_CLAUDE: fakeClaude(),
    CLAUDE_CONFIG_DIR: join(ROOT, 'internal/view/read/testdata/claude'),
    XDG_STATE_HOME: state,
}
const view = await onFreePort(
    (port) =>
        serve(join(ROOT, 'skein'), ['engine', 'web', '--file', join(ROOT, 'internal/formation/testdata/acme.toml'), '--addr', `127.0.0.1:${port}`], {
            env,
            up: /serving the view on/,
            check: answers(`http://127.0.0.1:${port}/healthz`),
        }),
    at(0),
).catch(fail)
let ref
try {
    ref = await onFreePort(
        (port) =>
            serve(process.execPath, [join(ROOT, 'e2e/parity/serve.mjs'), join(ROOT, 'site'), String(port)], {
                up: /^serving /m,
                check: answers(`http://127.0.0.1:${port}/test/reference/view.html`),
            }),
        at(1),
    )
} catch (e) {
    view.child.kill()
    fail(e)
}
const stop = () => {
    view.child.kill()
    ref.child.kill()
}
for (const s of ['SIGINT', 'SIGTERM']) process.on(s, () => (stop(), process.exit(130)))
const run = spawn(process.execPath, [script, '--build', `http://127.0.0.1:${view.port}/`, '--ref', `http://127.0.0.1:${ref.port}/`, '--out', join(ROOT, 'e2e/parity-report'), ...args], {
    cwd: join(ROOT, 'e2e'),
    stdio: 'inherit',
})
run.on('exit', (code, sig) => {
    stop()
    process.exit(code ?? (sig ? 1 : 0))
})
