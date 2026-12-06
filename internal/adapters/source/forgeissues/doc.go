// Package forgeissues is the first Tracker source
// (D29): the issues of a project's `[work] repo` on its forge, read as
// work items by a cursor on when each was last updated. It keeps a
// title's digest, never the title, and the state as the forge wrote it.
//
// It runs no program (R8): the listing comes through List, which the
// wiring fills with the forge's one reader, and a listing that cannot be
// read is ErrUnread, never an empty page (R5).
package forgeissues
