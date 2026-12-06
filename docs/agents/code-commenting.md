# Code commenting

## The governing rule

**One fact, one home. Code links to it, code doesn't restate it.**

The failure this prevents isn't verbosity. It's the same fact copied into three
places, each free to drift, none of them checked by anything. This repo is badly
exposed to it: one measurement tends to end up in a comment, in `AGENTS.md`, in
the commit message, and only one of those is the
record.

## Where a fact lives

Route on what invalidates the knowledge, not on how interesting it is.

| The knowledge is | Home |
|---|---|
| A contract a caller needs: units, bounds, what is mutated, what comes back on absence | Doc comment on the declaration |
| Non-obvious *why* about one specific line or block | Inline `//` at that line |
| A falsifiable claim about behaviour | A test |
| What the code used to do, or what a previous version got wrong | The commit message |
| A bug or a gap, with the evidence that it was real | [`docs/register/`](../register/README.md), cited by id (`B-014`) |
| A repo-wide invariant | `AGENTS.md`, cited from code by number (`R4`) |
| Work not yet done | An issue, referenced by the `TODO` |

**If a fact has a home, the code gets a reference rather than a copy.** One line,
enough to say which fact and why it applies here.

## What earns an inline comment

Knowledge that is local, non-obvious, and homeless. That is the whole test:

1. Why this code isn't the obvious code, and what breaks without it.
2. A coupling a reader can't see from here: "must stay in sync with X".
3. An ordering or concurrency constraint the code shape doesn't show.
4. A sentinel or magic value whose meaning isn't in the type.
5. A deliberate omission: something a reader will look for and not find.
6. A defect this shape prevents, when the shape looks wrong without it.

Everything else gets deleted.

## What's banned

1. **Restating the code.** Could somebody who has never seen this code write the
   comment just from the line below it? Delete it.
2. **Using the entity's own words** as its description.
3. **Pure decoration**: a rule of characters with no words. A heading with a rule
   trailing off it is fine, because the heading text is information.
4. **Narrating history.** What the code used to do, what the old comment said.
   That is the commit message.
5. **Restating a fact that has a home.** Cite it.
6. **Commented-out code.** Git has it.
7. **Emphasis inflation.** ALL-CAPS on most comments marks nothing.
8. **A comment apologising for unclear code.** Fix the code.

**When in doubt, delete.** A misleading comment measurably slows readers down. A
missing comment on small code shows no significant effect.

## Length and placement

1. **Cap of two or three lines.** Longer usually means a fact with a home elsewhere.
2. **Comment at complexity hotspots**, not uniformly.
3. **No ratio target, and none may be introduced.**
4. **A long comment on a small unit means the abstraction is wrong.** Fix the
   abstraction, then write the shorter comment.

## Doc comments

1. A doc comment documents the *interface*; an inline comment the *implementation*.
2. Document every exported symbol whose purpose isn't obvious from name and signature.
3. Don't restate the signature. State what it can't: units, bounds, what `nil` or
   empty means, what is mutated, what is spawned.
4. Unexported symbols are documented only when non-obvious. Names come first.

## TODOs

1. Format: `TODO: #<issue>, <what, and the condition for doing it>`.
2. A `TODO` without an issue reference is banned. A name is not a reference.

## Enforcement

A rule nobody can check is an opinion.

**Mechanised.** `gofmt`, `go vet`, `golangci-lint` and `govulncheck` run in
`task check`. There is no comment linter for Go, so the rules above are review-only
by necessity.

**Prefer a test to a comment.** A test is the only comment form that is falsifiable:
change the code without changing it and the build breaks. Whenever the knowledge is
a claim about behaviour, write a test instead, and **negative-test it**, because a
guard never seen to fail is unverified.

## Applying this to code that already exists

Don't sweep. Comments get rewritten when the code beneath them is touched, so the
change is reviewable in the same diff as the behaviour it describes.
