// The one launch of Chromium for the pictures (make screens, smoke, parity): the flags that make
// the rasteriser draw the same on a Mac and on Linux, so a picture is held without a tolerance.
// Fonts are the page's own (bundled, #452); these are the rest: text is drawn unhinted and
// with no subpixel colour, in sRGB, and on the CPU's rasteriser. Glyphs keep their subpixel
// positions: --disable-font-subpixel-positioning moved a line box (22 against the Mac's
// 22.59375, phone Home's tile value) and left more pixels apart on every phone picture (#192).
export const FLAGS = [
    '--font-render-hinting=none',
    '--disable-lcd-text',
    '--force-color-profile=srgb',
    '--disable-gpu',
]

/** Launch options for playwright's chromium. SKEIN_CHROMIUM_FLAGS=none leaves the flags off, to compare. */
export const launchOptions = () => ({ args: process.env.SKEIN_CHROMIUM_FLAGS === 'none' ? [] : FLAGS })
