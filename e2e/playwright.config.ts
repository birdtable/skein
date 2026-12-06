import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { defineConfig, devices } from '@playwright/test'
// @ts-expect-error: a plain ES module, with no types of its own
import { workers } from './lib/workers.mjs'

/**
 * skein view's browser journeys: the skein binary built from this tree
 * (make build), carrying its page, behind a stand-in of tailscale serve --set-path /skein,
 * in Chromium and WebKit on a phone, a tablet and a PC. `make e2e` builds and runs it.
 *
 * Projects are devices. Test files run side by side on a fixed number of workers
 * (lib/workers.mjs), each file's tests in order, and never a retry: a red journey
 * is a finding, not a coin flip.
 */
// A free port for the stand-in's proxy, the page's address, unless SKEIN_E2E_PORT names one: a
// fixed one is shared with every other checkout's journeys on the machine. The binary
// behind it finds its own (lib/stand-in.mjs). Set once, in the runner, so every
// worker that loads this file again reads the same.
process.env['SKEIN_E2E_PORT'] ??= execFileSync(process.execPath, [fileURLToPath(new URL('./lib/free-port.mjs', import.meta.url))]).toString().trim()
const PORT = +process.env['SKEIN_E2E_PORT']
const node = JSON.stringify(process.execPath)

export default defineConfig({
    testDir: './journeys',
    fullyParallel: false,
    workers: workers('e2e'),
    retries: 0,
    timeout: 240_000,
    expect: { timeout: 10_000 },
    outputDir: './test-results',
    reporter: [['list'], ['html', { outputFolder: 'playwright-report', open: 'never' }]],
    use: { baseURL: `http://127.0.0.1:${PORT}/skein/`, trace: 'retain-on-failure', screenshot: 'only-on-failure', actionTimeout: 15_000 },
    projects: [
        { name: 'phone-webkit', use: { ...devices['iPhone 14'], browserName: 'webkit' } },
        { name: 'phone-chromium', use: { ...devices['iPhone 14'], browserName: 'chromium' } },
        { name: 'tablet', use: { browserName: 'chromium', viewport: { width: 1024, height: 768 }, hasTouch: true, isMobile: false } },
        { name: 'pc', use: { browserName: 'chromium', viewport: { width: 1440, height: 900 } } },
    ],
    webServer: {
        command: `${node} lib/stand-in.mjs ${PORT}`,
        url: `http://127.0.0.1:${PORT}/skein/`,
        reuseExistingServer: false,
        stdout: 'pipe',
        // Playwright ends it with SIGKILL unless told otherwise, and a killed stand-in cannot remove its folder
        gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
    },
})
