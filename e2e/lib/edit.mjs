// edit routes one of the view's answers through a change of the test's own: the answer is
// fetched from the binary, handed to change, and what change leaves is what the page reads.
// An answer that isn't ok goes to the page as it came: under load the view answers 503 ("the
// view is busy", or its time limit), and the page asks again, as it does for any other
// answer that fails. Reading that body as the answer killed the whole run with "s.agents is
// not iterable".
//
//   await edit(page, '**/api/v1/p/acme/snapshot', (s) => { s.agents[0].state = 'idle' })

export const edit = (page, url, change) => page.route(url, (route) => editOne(route, change))

/** One answer through change, or as it came when it isn't ok: the handler edit installs. */
export async function editOne(route, change) {
    const r = await route.fetch()
    if (!r.ok()) return route.fulfill({ response: r })
    const body = await r.json()
    await change(body)
    await route.fulfill({ response: r, json: body })
}
