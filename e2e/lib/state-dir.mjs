// The stand-in's state folder and how it is left: the binary closes its index when it
// is told to end, so the folder is removed after it has, never before. A run that is
// killed hard still leaves one, which the next run's sweep removes once the pid in its name is
// gone.
//
//   makeState()               a folder named for this process
//   sweepStale()              removes the folders of processes that no longer run
//   closeDown(child, dir)     ends child, waits for it, then removes dir

import { mkdtempSync, readdirSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const PREFIX = 'skein-stand-in-'

export const makeState = (base = tmpdir()) => mkdtempSync(join(base, `${PREFIX}${process.pid}-`))

const runs = (pid) => {
    try {
        process.kill(pid, 0)
        return true
    } catch (e) {
        return e.code === 'EPERM'
    }
}

// sweepStale is the folders of dead stand-ins removed: [names].
export function sweepStale(base = tmpdir()) {
    const gone = []
    for (const name of readdirSync(base)) {
        const m = new RegExp(`^${PREFIX}(\\d+)-`).exec(name)
        if (m && !runs(+m[1])) {
            rmSync(join(base, name), { recursive: true, force: true })
            gone.push(name)
        }
    }
    return gone
}

// closeDown asks child to end and waits for its exit, killing it hard after wait ms, and only
// then removes dir: the binary writes its index as it closes.
export async function closeDown(child, dir, wait = 5000) {
    if (child.exitCode === null && child.signalCode === null) {
        const exited = new Promise((r) => child.once('exit', r))
        child.kill('SIGTERM')
        const timer = new Promise((r) => setTimeout(() => r('late'), wait))
        if ((await Promise.race([exited, timer])) === 'late') {
            child.kill('SIGKILL')
            await exited
        }
    }
    rmSync(dir, { recursive: true, force: true })
}
