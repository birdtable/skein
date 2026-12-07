// The page's own fonts (#192): IBM Plex Sans and JetBrains Mono come from the binary, so a machine
// that has neither installed still draws the design, and nothing is fetched off the box. The page
// is read on the example data (?demo=1) under the /skein prefix; a font file that was not served,
// or a heading that fell to the system's sans, fails here, not only in a picture on one machine.
import { expect, test } from "@playwright/test";
import { load, watch } from "../lib/checks.ts";

test("the display and mono faces are the binary's own, loaded, and drawn", async ({
  page,
}) => {
  const errs = watch(page);
  const files: string[] = [];
  page.on("response", (r) => {
    if (/\.woff2?(\?|$)/.test(r.url())) files.push(r.url());
  });
  await page.goto("p/northwind/?demo=1");
  await load(page, true);
  const base = new URL(page.url()).origin;
  const seen = await page.evaluate(async () => {
    await document.fonts.ready;
    const faces = [...document.fonts]
      .filter((f) => f.status === "loaded")
      .map((f) => `${f.family.replace(/"/g, "")} ${f.weight}`);
    // WebKit writes a computed family's name without quotes, Chromium with them
    const first = (family: string) => {
      for (const e of document.querySelectorAll("body *")) {
        if (!e.textContent?.trim() || !e.getClientRects().length) continue;
        const used = getComputedStyle(e).fontFamily;
        if (used.replace(/^["']/, "").startsWith(family)) return used;
      }
      return "";
    };
    return {
      faces,
      display: first("IBM Plex Sans"),
      mono: first("JetBrains Mono"),
      plex: document.fonts.check('600 16px "IBM Plex Sans"'),
      jb: document.fonts.check('500 13px "JetBrains Mono"'),
    };
  });
  expect(seen.display, "a visible element in IBM Plex Sans").toContain(
    "IBM Plex Sans",
  );
  expect(seen.mono, "a visible element in JetBrains Mono").toContain(
    "JetBrains Mono",
  );
  expect(seen.plex && seen.jb).toBe(true);
  for (const f of [
    "IBM Plex Sans 400",
    "IBM Plex Sans 500",
    "IBM Plex Sans 600",
    "JetBrains Mono 400",
    "JetBrains Mono 500",
  ]) {
    expect(seen.faces, `${f} loaded from the page's own files`).toContain(f);
  }
  expect(files.length).toBeGreaterThan(0);
  expect(
    files.filter((u) => !u.startsWith(base + "/")),
    "no font fetched from another origin",
  ).toEqual([]);
  expect(errs).toEqual([]);
});
