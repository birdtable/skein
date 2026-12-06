// The contract's golden files, copied whole into test/contract/, so the page's tests read the
// shapes the server answers. `--check` says whether the copy is the source, byte for byte.
//
//   node scripts/goldens.mjs           copy internal/app/query/shape/testdata into test/contract
//   node scripts/goldens.mjs --check   exit 1 when they differ

import { readdirSync, readFileSync, writeFileSync, rmSync, mkdirSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const FROM = join(ROOT, '../internal/app/query/shape/testdata')
const TO = join(ROOT, 'test/contract')
const names = (d) =>
    readdirSync(d)
        .filter((n) => n.endsWith('.json'))
        .sort()

if (process.argv.includes('--check')) {
    const want = names(FROM)
    let have = []
    try {
        have = names(TO)
    } catch {
        /* no copy at all: every file is missing */
    }
    const bad = [...new Set([...want, ...have])].filter(
        (n) =>
            !want.includes(n) ||
            !have.includes(n) ||
            !readFileSync(join(FROM, n)).equals(readFileSync(join(TO, n))),
    )
    if (bad.length) {
        console.log(
            'goldens: site/test/contract is not internal/app/query/shape/testdata: ' +
                bad.join(', ') +
                '; run npm run goldens',
        )
        process.exitCode = 1
    } else console.log('goldens: site/test/contract is the contract, ' + want.length + ' files')
} else {
    rmSync(TO, { recursive: true, force: true })
    mkdirSync(TO, { recursive: true })
    for (const n of names(FROM)) writeFileSync(join(TO, n), readFileSync(join(FROM, n)))
    console.log('goldens: copied ' + names(FROM).length + ' files into site/test/contract')
}
