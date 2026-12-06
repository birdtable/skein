// The tests' stand-in for claude (internal/tooling/standin), built once per process into a
// folder of its own, which goes when the process exits.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..')

let built
export function fakeClaude() {
    if (!built) {
        const dir = mkdtempSync(join(tmpdir(), 'skein-claude-'))
        process.on('exit', () => rmSync(dir, { recursive: true, force: true }))
        built = join(dir, 'claude')
        execFileSync('go', ['build', '-o', built, './internal/tooling/standin/claude'], { cwd: ROOT, stdio: ['ignore', 'inherit', 'inherit'] })
    }
    return built
}
