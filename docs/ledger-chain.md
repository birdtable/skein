# The ledger's chain: what it can hold, and what to do about it

The ledger is one line for every action skein took or refused, with its reason.
skein-engine keeps it in each fleet's database, whether or not it owns the fleet, and a
command, a hook and the view write and read it through the Engine's socket. It is the
one store skein cannot rebuild: the index, the views and the morning report can all be
thrown away and read again from it. It cannot be read again from anything.

With the Engine down no line is recorded, and the command says so in one line. A read
then is an error, never an empty ledger, so nothing is started on it. skein reads no
`runs.jsonl`: one in its state folder stays where it is.

Every line is **chained**, each machine's lines a chain of their own. A line carries:

- `seq`, its place: 1 for the first chained line, and one more for each line after it;
- `payload_digest`, sha256 of the line without its three hashes, in RFC 8785's
  canonical form;
- `prev_hash`, the `hash` of the line before it, or 64 zeros (Genesis) for the first;
- `hash`, sha256 of `prev_hash`'s 32 bytes followed by the digest's 32.

Change one byte of a line, or take a line out, and the arithmetic stops adding up at
that line. That is the whole point: the chain does not stop anyone editing it, but it
makes an edit show.

## Who reads the chain

`skein fleet history --check` checks the chain. It asks the Engine through its socket for the fleet's
lines, a JSON object a line, and checks each machine's chain on its own with `Verify`,
in `internal/facts/ledger`: one line a machine, the chain whole with its head, or the
line where it breaks and its kind from the table below. `--machine NAME` checks one
machine's chain. It never opens the database, and only reads. It exits 0 when every
chain holds, 1 when one breaks, and 4 when the Engine could not be read. A row changed
in the database, in a column or in the payload kept for it, breaks as `digest`.

What it reports is a count of the lines it read, how many of them came before the
chain began (**unchained**), and the first line that breaks the chain with how it
breaks:

| Kind | What it means |
|---|---|
| `bad_line` | not one JSON object, a name in it twice, only some of the chain's fields, a number the chain does not hash, or a line with no chain fields after the chain began |
| `seq_gap` | a `seq` that is not the line before's plus one (or 1 for the chain's first) |
| `prev_hash` | a `prev_hash` that is not the line before's `hash` (or Genesis for the first) |
| `digest` | the line's content is not what its `payload_digest` was made from |
| `hash` | the `hash` is not sha256 of the line's `prev_hash` and digest |
| `torn_tail` | the last line has no newline: a write cut short |

It stops at the first break. It reads past nothing.

## Anchors

A chain shows an edit only to someone who knew what it said before. With `[record]
anchor` set in the roster, skein-engine's worker for the fleet sends the head of this
machine's chain, as the Engine keeps it, to that time stamp service or folder, after a
round of its watch, when `every` has passed since the last try. The head is a hash:
no line of the ledger leaves the machine. Receipts are kept in `anchors/<project>` in
skein's state folder. A send that fails writes a gap with its reason, is tried again
the next time one is due, and holds nothing back. An empty chain, or a head already
anchored, sends nothing. Today the Engine's chain gets a line when the machine that
orchestrates the fleet is first recorded or changes, and a restore's `gap` line, not
for the actions in the local ledger file.

`skein fleet history --check` lists each anchor and gap under its machine's chain, and exits 1 when
the chain no longer holds a line it was anchored at. It checks the line's hash against
the anchor's row, not the receipt itself. A chain removed whole has no line to list
its anchors under.

## The states

Each state is a file of ledger lines in `internal/facts/ledger/testdata/states/`.
`TestTheRunbookSaysWhatVerifySays` holds every row of this table to what `Verify`
says of its file, word for word. Change a row, or what `Verify` does, and that test
goes red. The Engine gives each line its `seq` and hashes as it commits it, so a chain
it keeps is `chained`; a `tampered` or `deleted` one is a database somebody edited. The
other states are of a file of lines handed to `Verify`.

| State | Fixture | What Verify says |
|---|---|---|
| unchained | `unchained.jsonl` | 3 lines, 3 unchained, holds |
| chained | `chained.jsonl` | 3 lines, 0 unchained, holds |
| upgraded | `upgraded.jsonl` | 5 lines, 2 unchained, holds |
| restarted | `restarted.jsonl` | 3 lines, 0 unchained, fails at line 3: bad_line |
| tampered | `tampered.jsonl` | 2 lines, 0 unchained, fails at line 2: digest |
| deleted | `deleted.jsonl` | 2 lines, 0 unchained, fails at line 2: seq_gap |
| torn | `torn.jsonl` | 3 lines, 0 unchained, fails at line 3: torn_tail |
| torn-appended | `torn-appended.jsonl` | 3 lines, 0 unchained, fails at line 3: bad_line |

### Tampered

**What it is.** A line whose content was changed after it was written: here,
`queued 2` became `queued 9` in a reason.

**Verify** fails at that line: `digest`, because the content no longer matches its
`payload_digest`. An edit to a hash field instead shows as `hash` on that line, or as
`prev_hash` on the line after it.

**What to do.**

1. Keep the database exactly as it is, and copy it somewhere it cannot be changed. It
   is now evidence.
2. Find out who could write the state folder. The chain says which line changed, not
   who changed it.
3. If you keep a copy made before the edit, such as a backup, compare the two from the line `Verify` names. Do not reseal the
   edited line: a chain recomputed over an edit is a forgery that passes.

### Deleted

**What it is.** A line taken out of the middle of the chain.

**Verify** fails at the line after the gap: `seq_gap`. That is line 2 here, which
carries seq 3 where 2 should be.

**What to do.** As for tampered. A deletion is an edit.

## What the ledger refuses

A line is committed whole or not at all. Each of these is refused with an error, and
nothing is written:

- **No state folder or no fleet.** skein's state folder is not known, or the line names
  no project.
- **An action that is not skein's.** An action word that is neither one of skein's own
  (`words.LedgerKinds`) nor namespaced, such as `acme.reconciled`.
- **A number the chain does not hash.** A number that is not an integer, or one past
  plus or minus 2^53 (`ErrNotChainable`), which another verifier would spell
  differently. Write such a value as a string.
- **A long line.** A line longer than 8 KiB (`MaxLine`). A reason is a sentence.
- **No Engine.** The Engine does not answer. The line is dropped, the error returned,
  and the caller decides. A hook fails open (R9).
