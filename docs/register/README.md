# The register

Every bug and every gap, each with an id that never changes and a state that does. Nothing
found is allowed to live only in a chat log or a design doc. Ids are never reused, so a
commit, a test or a comment can cite one for good.

A bug is skein doing something other than what it says. A gap is something asked for that
skein does not do at all.

## One file per row

Each row is a file in this folder named by its id (`<id>.md`), so branches
built side by side add and change different files and never meet in one table:

    # <id> · fixed

    What it did: one paragraph, with the evidence that it was real.

    **Fixed by:** what fixed it, its test, and a link to the pull request or commit

A gap's last line is `**Where:**`, the code or design it lives in. A fixed row links the
pull request that fixed it, or the commit, for the ones that landed before pull requests
did. A branch pushed before its pull request has a number writes `(PR_LINK)` and puts the
link in its place once it has one; a push to main refuses a row that still holds it, or a link to a branch, naming it, and a branch push does not
(the `register-placeholder` member of `task pre-push`). `task register` prints the whole register as one table,
bugs then gaps, and the test in `internal/tooling/register`, which the gate runs, refuses a
row that is not whole: an id that is not its file's name, a state below that is not one of
these, a missing paragraph, or a fixed row with neither a link nor `PR_LINK`, or with
both. The old rows `unlinked.txt` in `internal/tooling/register` names are the exception: fixed
rows that had no link, and rows the table held as one cell (a heading, then a paragraph, no
state), kept as they were. That list only shrinks.

A branch cut before this folder existed, or a merge that brings back a single table,
runs `task register-split`: it writes every row of the table as a file, this README, and
removes the table, so no row is merged by hand. It writes a file only for an id this folder has
none for, checks that each row prints back as the line it read, and stops, naming it, on a row
that is not whole. A branch that changed a row already here changes its file.

## States

    fixed     fixed in the tree, with a test that fails against the old code
    open      found, reproduced, still there
    built     the design was followed and the code is in the tree
    named     known, no design
    parked    designed, and set aside until someone schedules it

A state may say more after its word: `fixed for Superset`.

## The numbers

Ids come in ranges, one range to the work that opened it (B and G alike), and the numbers jump
where parts were built side by side. Every fixed row links the pull request that fixed it, and
that, not a list here, says what an id came with. The head says no more than this so that two
branches never edit it, and a union merge cannot copy it.

That list closed when the register became a folder. A range given out since is written
nowhere but in the ids it uses, so no two branches edit one line to claim theirs. Two
branches that take the same id meet as two files of one name, which git will not merge
quietly, and one takes the next.
