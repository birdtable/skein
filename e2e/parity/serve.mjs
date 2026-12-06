// The reference's files over HTTP on loopback, for make parity: site/ as it is, so the
// reference finds its fonts in node_modules as the page's build does.
//   node parity/serve.mjs <dir> <port>
import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'

const [dir, port] = [path.resolve(process.argv[2] || '.'), +(process.argv[3] || 7463)]
const TYPES = { '.html': 'text/html; charset=utf-8', '.css': 'text/css', '.js': 'text/javascript', '.woff2': 'font/woff2', '.woff': 'font/woff', '.svg': 'image/svg+xml', '.png': 'image/png' }
http.createServer((req, res) => {
    const p = path.join(dir, decodeURIComponent(new URL(req.url, 'http://x').pathname))
    if (!p.startsWith(dir) || !fs.existsSync(p) || fs.statSync(p).isDirectory()) {
        res.writeHead(404).end()
        return
    }
    res.writeHead(200, { 'Content-Type': TYPES[path.extname(p)] || 'application/octet-stream' })
    fs.createReadStream(p).pipe(res)
})
    .once('error', (e) => {
        console.error(`serve: ${e.message}`)
        process.exit(1)
    })
    .listen(port, '127.0.0.1', () => console.log(`serving ${dir} on 127.0.0.1:${port}`))
