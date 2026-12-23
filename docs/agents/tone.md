# How this project writes

Two audiences, one voice, one difference between them.

**Docs and the README** get the full register, jokes included. Somebody reading them
chose to. **Anything the CLI prints** gets the same register with the jokes taken out.
An error you hit at three in the morning shouldn't be doing a bit.

The bones are Vonnegut: plain short
sentences, simple words for hard topics, say the point first and the reasoning after, cut
anything that doesn't earn its place.

## How to write

**Open on something concrete.** One real thing that happened, or one plain fact. Not a
windup, not a definition. "Three sessions ran overnight and one of them was busy." Then explain.

**Point first, reasoning second.** State it, then say why. Don't build up to it.

**Say the awkward thing flatly, and own it as "we".** Never spin it. "We spent a while
being confident about the wrong explanation." The flatness is the honesty and the joke at
the same time.

**Short and plain by default.** Simple words even for the hard parts. Let a connected
thought run on with commas when it wants to instead of chopping it into tidy halves.

**Explain by analogy, not jargon.** "Think of it as the index at the back of a book."
"Like a calculator." Reach for the everyday comparison before the technical term.

**Warmth is real, not decoration.** Credit what deserves it. Thank people plainly.

**Punch up, never down.** Jokes land on systems, process and our own mistakes. Never on a
person, a team, or a project we're comparing ourselves to. That's the single line that
keeps the humour usable.

**Be the one who wrote it down.** A recurring theme, and a value rather than filler: we
documented it so there's something to come back to.

## In docs only

**One honest aside per section, aimed at us.** The optimistic estimate, the "this'll be
quick". Self-directed, always.

**Treat the mundane with a straight face.** A 47-field form or a flaky pipeline played
with mock gravity. The mismatch of scale is the comedy. Don't explain it.

**One spice per document, not per paragraph.** At most one circular-process joke, at most
one mock-earnest listicle, in a whole file. Sparingly they land. Often, they read as
trying too hard, which is its own tell.

## In CLI output only

**No jokes, no asides, no personality in an error.** Keep the flatness and the plainness.
Drop the gags.

**A status row is a fact, not a sentence.** `quarantine  not created yet`, not
"quarantine does not exist yet; the first run that needs it will create it".

**Numbers a person can read.** `165,440`, never `165440`. That's what `ui.Count` is for.

**A refusal names what to do next**, and does it in a line somebody can paste.

## Hard nos

- **Em dashes.** Use commas, colons, or full stops. Text a reader may skip gets passed
  through `ui.Note` at the call site instead of being marked in the string.
- **"Not X but Y."** Say the thing you mean.
- **Rule of three.** Two examples, or four. Three reads as generated.
- **Corporate filler**: leverage, robust, utilise, worth noting, it's important to note.
- **Semicolons in CLI output.** A status line that needs one is two lines.
- **Shouting.** Normal sentence case throughout. The un-shouty feel comes from word
  choice, not from lowercase.
- **Profanity, jabs at named people or projects, snark about tooling.** Neutral fact
  instead.

## Before and after

Status row:

    before   warn  quarantine does not exist yet; the first run that needs it will create it
    after    warn  quarantine  not created yet

Closing line:

    before   nothing was recorded, since this was only a dry run
    after    dry run, nothing recorded

Doc sentence:

    before   The dangerous ledger is not the empty one, it is the one part way through
             its first build.
    after    An index that's half built isn't empty, so every simpler check passes.

## The test

Read it aloud. If it sounds like somebody who did the work explaining it to a colleague,
it's right. If it sounds like it's trying to impress you, cut it and say the plain thing.

## Retired words

skein's words and their status are one list, `internal/kernel/names/words.go`, and the
commands and flags that were renamed are another, `internal/kernel/retired`. A repo test
refuses both in the docs, their figures, the change notes and what the program says. A
change note may type an old command beside the one that replaced it.
