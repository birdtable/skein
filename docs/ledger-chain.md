# The ledger's chain: what runs.jsonl can hold, and what to do about it

`runs.jsonl`, in skein's state folder, is the ledger: one line for every action skein
took or refused, with its reason. It is the one store skein cannot rebuild. The index,
the views and the morning report can all be thrown away and read again from it. It
cannot be read again from anything.

Since schema 2 every line skein writes there is **chained**. Each line
carries:

- `seq`, its place: 1 for the first chained line, and one more for each line after it;
- `payload_digest`, sha256 of the line without its three hashes, in RFC 8785's
  canonical form;
- `prev_hash`, the `hash` of the line before it, or 64 zeros (Genesis) for the first;
- `hash`, sha256 of `prev_hash`'s 32 bytes followed by the digest's 32.

Change one byte of a line, or take a line out, and the arithmetic stops adding up at
that line. That is the whole point: the chain does not stop anyone editing the file,
but it makes an edit show.

There is one file. The chain starts inside `runs.jsonl` itself, after whatever an
older skein wrote there. Nothing is moved, frozen or migrated.

## Who reads the chain

`Verify`, in `internal/facts/ledger`, reads a `runs.jsonl` once, a line at a time, and
says where the chain first breaks, or that it holds. No skein command runs it over the
file: this page is what the function says, and the fixtures below are how that is held.

`skein verify` runs it over the ledger skein-engine keeps in a fleet's database, where
each machine's lines are a chain of their own. It asks the Engine through its socket
for the fleet's lines, as the file would hold them, and checks each machine's chain on
its own: one line a machine, the chain whole with its head, or the line where it
breaks and its kind from the table below. `--machine NAME` checks one machine's chain.
It never opens the database, and only reads. It exits 0 when every chain holds, 1 when
one breaks, and 4 when the Engine could not be read. A row changed in the database, in
a column or in the payload kept for it, breaks as `digest`.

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

`skein verify` lists each anchor and gap under its machine's chain, and exits 1 when
the chain no longer holds a line it was anchored at. It checks the line's hash against
the anchor's row, not the receipt itself. A chain removed whole has no line to list
its anchors under.

## The states

Each state is a file in `internal/facts/ledger/testdata/states/`, written by `Append`
itself, with whatever an older skein, a crash or a person did to it around that.
`TestTheRunbookSaysWhatVerifySays` holds every row of this table to what `Verify`
says of its file, word for word. Change a row, or what `Verify` does, and that test
goes red.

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

### Unchained

**What it is.** A file only a skein before schema 2 wrote: schema 1 lines, no chain fields.

**Verify** counts every line as unchained and says the file holds. There is no chain
to break.

**What to do.** Nothing. The next line any skein that writes schema 2 writes starts the chain,
at seq 1 onto Genesis, after the old lines.

### Chained

**What it is.** A file every line of which a chained skein wrote: seq 1, 2, 3 and on,
each `prev_hash` the line before's `hash`.

**Verify** says it holds.

**What to do.** Nothing.

### Upgraded

**What it is.** The common case on a machine that ran skein before schema 2: the old
unchained lines, then a chain from seq 1 that the first upgraded skein began.

**Verify** counts the old lines as unchained, holds the chain after them, and says the
file holds. The unchained lines are not proof of anything. They are only not a
failure, because they are what the file was before there was a chain.

**What to do.** Nothing.

### Restarted

**What it is.** An unchained line in the middle of a chain, and a new chain from seq 1
after it. This is what two skeins of different ages writing to one machine's state
folder leave. The older one writes a schema 1 line. The next chained skein finds a
last line with no hash, which is exactly what it finds in an unchained file, and
starts the chain again onto Genesis.

**Verify** fails at the old skein's line: `bad_line`. An unchained line after the
chain began is a break, because a line anyone can write without a hash, followed by a
fresh chain, is what a forged tail would look like too.

**What to do.**

1. Find the older skein. The `bad_line`'s own line says when it was written and, in
   `by`, which agent or person asked for it, so which session ran the old binary.
   `skein version` from each path skein is installed at on the machine says which
   binary is which.
2. Stop it, and upgrade it or take it off the machine. Every skein that writes to one
   state folder must write schema 2.
3. Leave `runs.jsonl` as it is. Do not delete the old line, and do not hand-edit the
   seqs to join the two chains: that is the edit the chain exists to show, and it will
   show (`seq_gap`, `prev_hash` or `digest`, wherever the edit lands). The break is the
   record that two versions wrote here, which is true.

### Tampered

**What it is.** A line whose content was changed after it was written: here,
`queued 2` became `queued 9` in a reason.

**Verify** fails at that line: `digest`, because the content no longer matches its
`payload_digest`. An edit to a hash field instead shows as `hash` on that line, or as
`prev_hash` on the line after it.

**What to do.**

1. Keep the file exactly as it is, and copy it somewhere it cannot be changed. It is
   now evidence.
2. Find out who could write the state folder. The chain says which line changed, not
   who changed it.
3. If you keep a copy made before the edit, such as a backup, compare the two from the line `Verify` names. Do not reseal the
   edited line: a chain recomputed over an edit is a forgery that passes.

### Deleted

**What it is.** A line taken out of the middle of the chain.

**Verify** fails at the line after the gap: `seq_gap`. That is line 2 here, which
carries seq 3 where 2 should be.

**What to do.** As for tampered. A deletion is an edit.

### Torn

**What it is.** The last line was cut short, with no newline, because the machine or
skein stopped in the middle of a write.

**Verify** fails at it: `torn_tail`.

**What to do.** Nothing by hand. The next `Append` ends the fragment with a newline
and chains its own line to the last whole line before it, so nothing is glued to the
fragment and nothing after it is lost. That gives the next state.

### Torn, then appended

**What it is.** A torn fragment that a later `Append` ended with a newline, with the
chain carrying on past it.

**Verify** fails at the fragment, now a whole line that is not JSON: `bad_line`.

**What to do.** Leave it. The chain on either side of the fragment is whole, and the
fragment is the honest record of a crash.

## What Append refuses

`Append` writes one line or none. Each of these is refused with an error, and nothing
is written:

- **No state folder.** skein's state folder is not known.
- **An action that is not skein's.** An action word that is neither one of skein's own
  (`words.LedgerKinds`) nor namespaced, such as `acme.reconciled`.
- **A number the chain does not hash.** A number that is not an integer, or one past
  plus or minus 2^53 (`ErrNotChainable`), which another verifier would spell
  differently. Write such a value as a string.
- **A long line.** A line longer than 8 KiB (`MaxLine`) once sealed. A reason is a
  sentence.
- **A busy file.** Another process holding the file's append for more than 2 seconds.
  The line is dropped, the error returned, and the caller decides. A hook fails open
  (R9).
- **A finished context.** A context already done, for `AppendContext`.
