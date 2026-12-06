// Lets `node --test` load the site's TypeScript modules as they are. Node strips the types
// itself, but does not resolve an import written without its extension ("./format"), which
// is how Astro's bundler wants them written. This tries ".ts" when such an import is not
// found. Loaded with `node --import ./scripts/ts-resolve.mjs` (testing standard T6); no
// dependency, and nothing in src/ changes for the tests.

import * as module from 'node:module'

// An older Node has neither the hook nor the type stripping, and failed with a message about
// neither: said here, before anything is loaded, with the exit code of a check that could not run.
if (typeof module.registerHooks !== 'function' || !process.features.typescript) {
    console.error(
        'ts-resolve: Node ' +
            process.versions.node +
            " cannot load the site's TypeScript (it needs module.registerHooks and type" +
            ' stripping, Node 22.18 or newer); put a newer Node first on PATH (AGENTS.md)',
    )
    process.exit(2)
}

module.registerHooks({
    resolve(specifier, context, next) {
        try {
            return next(specifier, context)
        } catch (e) {
            const relative = specifier.startsWith('./') || specifier.startsWith('../')
            if (
                e &&
                e.code === 'ERR_MODULE_NOT_FOUND' &&
                relative &&
                !/\.[a-z]+$/i.test(specifier)
            ) {
                return next(specifier + '.ts', context)
            }
            throw e
        }
    },
})
