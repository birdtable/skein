// After astro build: every URL the built page holds made relative, so the page works under
// any prefix (tailscale serve --set-path, a reverse proxy). Astro writes its assets as
// /_astro/…, from the root; the pages get {{root}} in front instead, which the binary fills
// per page (./ at /, ../../ at /p/<project>/, internal/surfaces/view/web), and a stylesheet's url()
// is made relative to the stylesheet, which sits beside what it names. Then it checks that
// no absolute URL is left, and stops the build if one is.

import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const DIST = join(resolve(dirname(fileURLToPath(import.meta.url)), '..'), 'dist')
const files = (d) =>
    readdirSync(d, { withFileTypes: true }).flatMap((e) =>
        e.isDirectory() ? files(join(d, e.name)) : [join(d, e.name)],
    )
const left = []
for (const f of files(DIST)) {
    let s = readFileSync(f, 'utf8')
    if (f.endsWith('.html')) {
        s = s.replace(/\b(src|href)="\/(?!\/)/g, '$1="{{root}}')
        if (/\b(?:src|href)="\/|\b(?:src|href)="https?:/.test(s)) left.push(f)
    } else if (f.endsWith('.css')) {
        s = s.replace(/url\(\/_astro\//g, 'url(./')
        if (/url\(\s*['"]?(?:\/|https?:)/.test(s)) left.push(f)
    } else if (f.endsWith('.js')) {
        if (/["'`]\/_astro\//.test(s)) left.push(f)
        continue
    } else continue
    writeFileSync(f, s)
}
if (left.length) {
    console.error(
        'relative: an absolute URL is left in ' +
            left.map((f) => f.slice(DIST.length + 1)).join(', '),
    )
    process.exit(1)
}
console.log('relative: every URL in dist/ is relative to the page')
