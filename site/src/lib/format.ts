// The escaping every value written as markup goes through (html.ts), and the unread dash.
// Pure: nothing here reads the page, so node --test runs it.

/** Every character that means markup, as a character reference: text, and quoted attributes. */
export const esc = (s: unknown): string =>
    String(s ?? '').replace(/[&<>"'`]/g, (c) => '&#' + c.charCodeAt(0) + ';')

/** R5's mark for a value nobody read. */
export const UNREAD = '—'
