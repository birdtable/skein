// @ts-check
import { defineConfig } from 'astro/config'

// The dev server's skein view, named each time and never assumed, as a dev server
// names its upstream. The page asks it for the contract through this proxy:
// SKEIN_VIEW=http://127.0.0.1:7420 npm run dev
// Without it the dev server still serves the page, which runs on ?demo=1. The config runs
// in Node, and the site carries no Node types: the one variable is read untyped.
const fromEnv = /** @type {any} */ (globalThis).process?.env?.SKEIN_VIEW
const VIEW = typeof fromEnv === 'string' ? fromEnv : ''

/** @type {import('astro').AstroIntegration} */
const devView = {
    name: 'skein-dev-view',
    hooks: {
        'astro:config:setup': ({ command, updateConfig }) => {
            if (command !== 'dev' || !VIEW) return
            updateConfig({
                vite: { server: { proxy: { '/api': { target: VIEW, changeOrigin: true } } } },
            })
        },
    },
}

export default defineConfig({
    output: 'static',
    // The markup keeps its whitespace as the approved mock-up's does: a space between two
    // inline elements is part of the design.
    compressHTML: false,
    devToolbar: { enabled: false },
    integrations: [devView],
    // One file per page (index.html, project.html), which the binary serves at / and at
    // /p/<project>/ (internal/surfaces/view/web).
    build: { format: 'file', inlineStylesheets: 'never' },
    // Nothing inline and nothing as a data: URI, so the server's policy can say 'self' and
    // nothing else.
    vite: { build: { assetsInlineLimit: 0 } },
})
