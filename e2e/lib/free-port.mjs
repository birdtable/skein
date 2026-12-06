// Ports on loopback that nothing listens on, for the browser runs: a fixed port is shared with
// every other checkout's make verify on the machine, and a second run there either failed to
// start or read the other checkout's binary, as make page-tests once did.
//
// A port picked free can be taken before the server binds it: by another run, or by any
// outgoing connection, since the kernel hands those out of the same range. So a server is
// started on a port with onFreePort, which picks again when the server could not have it,
// and a server is only taken as up once it says itself that it is.
//
//   node lib/free-port.mjs        prints a port

import { spawn } from 'node:child_process'
import net from 'node:net'
import { fileURLToPath } from 'node:url'
import { startBudget } from './workers.mjs'

export const freePort = () =>
    new Promise((resolve, reject) => {
        const s = net.createServer()
        s.once('error', reject)
        s.listen(0, '127.0.0.1', () => {
            const got = s.address().port
            s.close(() => resolve(got))
        })
    })

// Taken is a server that could not have its port: the caller picks another.
export class Taken extends Error {}

// onFreePort is start(port) on a free port, picked again while start throws Taken, at most
// tries times: { port, ...what start returned }.
export async function onFreePort(start, { tries = 5, pick = freePort } = {}) {
    let last
    for (let i = 0; i < tries; i++) {
        const port = await pick()
        try {
            return { port, ...(await start(port)) }
        } catch (e) {
            if (!(e instanceof Taken)) throw e
            last = e
        }
    }
    throw new Error(`no free port held in ${tries} tries on 127.0.0.1: ${last.message}`)
}

// serve starts cmd and resolves { child } once its output matches up and, when check is
// given, check() is true while it still runs. A child that exits first is Taken: it could
// not have its port, or it found its port answered already. It has startBudget's time to come
// up, which follows the load, and past it the error says it is a start timeout and at what load.
// It resolves with the ms it took to come up, so a run can say how close to its budget
// a start came.
export function serve(cmd, args, { up, check = async () => true, env = process.env, budget = startBudget() }) {
    return new Promise((resolve, reject) => {
        const t0 = Date.now()
        const child = spawn(cmd, args, { env, stdio: ['ignore', 'pipe', 'pipe'] })
        let out = ''
        let said = false
        let done = false
        const finish = (err) => {
            if (done) return
            done = true
            clearTimeout(timer)
            if (err) {
                child.kill()
                reject(err)
            } else resolve({ child, startMs: Date.now() - t0, budget })
        }
        const timer = setTimeout(
            () => finish(new Error(`${cmd} did not come up in ${budget.why}: a start timeout, not a failed test\n${out}`)),
            budget.ms,
        )
        const poll = async () => {
            while (!done && child.exitCode === null) {
                if (await check().catch(() => false)) {
                    // the one that answers is this child only if it still runs after it said so
                    await new Promise((r) => setTimeout(r, 200))
                    if (child.exitCode === null) return finish()
                    return
                }
                await new Promise((r) => setTimeout(r, 100))
            }
        }
        const read = (b) => {
            out += b
            if (!said && up.test(out)) {
                said = true
                poll()
            }
        }
        child.stdout.on('data', read)
        child.stderr.on('data', read)
        child.on('error', (e) => finish(e))
        child.on('exit', (code) => finish(new Taken(`${cmd} exited (${code}) before it was up:\n${out.trim()}`)))
    })
}

if (process.argv[1] === fileURLToPath(import.meta.url)) console.log(await freePort())
