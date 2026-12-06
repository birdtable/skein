# The ledger's test data

- `ledger.jsonl` is a made-up `runs.jsonl`, and `ledger.golden` is the facts the feeder reads
  from it (`TestTheLedgerFactsOverTheFixtureAreGolden`; `SKEIN_GOLDEN=write go test` writes it
  again).
- `chain-vectors.jsonl` is a chain of six made-up ledger lines, made by `jq` and `sha256sum` and
  never by skein. The writer and the verifier are
  written against these vectors, so the first code that makes a hash is not also the code
  that says what the hash should be. `TestTheVectorsAreArithmetic` and
  `TestTheVectorsAreCanonical` (`vectors_test.go`) hold them.
- `broken/` is the vectors' six lines as a ledger stream, with one change on line 3 in each file:
  a digest, a hash, a prev_hash, a seq, a key or a value changed in one byte, or the line
  deleted. `TestVerify` (`verify_test.go`) holds each to be one change from the vectors and
  names its line and kind.

## The chain vectors

Each line of `chain-vectors.jsonl` is one link:

| key | what it is |
|---|---|
| `n` | the link's place, from 1 |
| `payload` | the line as canonical JSON, kept literally: `jq -cS`, keys sorted, no spaces, no floats |
| `payload_digest` | sha256 of the payload's bytes, lowercase hex |
| `prev_hash` | the link before's `hash`; 32 zero bytes for the first |
| `hash` | sha256 of `prev_hash`'s 32 bytes followed by `payload_digest`'s 32, the bytes and not their hex |

The payloads are ASCII and hold no `<`, `>` or `&`: canonical forms disagree on how those
are escaped, and the vectors fix only what every one agrees on.

They were made with jq 1.8.2, the Mac's `sha256sum` and `xxd`, by running this from this
folder. Running it again gives the same file:

```sh
set -eu
prev=0000000000000000000000000000000000000000000000000000000000000000
n=0
: > chain-vectors.jsonl
while IFS= read -r line; do
  n=$((n + 1))
  payload=$(printf '%s' "$line" | jq -cS .)
  digest=$(printf '%s' "$payload" | sha256sum | cut -d' ' -f1)
  hash=$(printf '%s%s' "$prev" "$digest" | xxd -r -p | sha256sum | cut -d' ' -f1)
  jq -cn --argjson n "$n" --arg payload "$payload" --arg digest "$digest" --arg prev "$prev" --arg hash "$hash" \
    '{n: $n, payload: $payload, payload_digest: $digest, prev_hash: $prev, hash: $hash}' >> chain-vectors.jsonl
  prev=$hash
done <<'LINES'
{"schema":2,"machine":"box","seq":1,"at":"2026-11-02T09:00:00Z","project":"acme","agent":"hub","action":"started","reason":"declared and not running","by":"operator","config":"c1","class":"full"}
{"schema":2,"machine":"box","seq":2,"at":"2026-11-02T09:05:00Z","project":"acme","agent":"builder-2","action":"sent","reason":"a note from hub, 41 characters","by":"hub","ticket":"acme/skein#12","run_id":"r-1","class":"full"}
{"schema":2,"machine":"box","seq":3,"at":"2026-11-02T09:10:00Z","project":"acme","agent":"builder-2","action":"queued","reason":"cap: 4 of 4 running","by":"hub","fresh":true,"class":"full"}
{"schema":2,"machine":"box","seq":4,"at":"2026-11-02T09:20:00Z","project":"acme","agent":"builder-2","action":"resumed","reason":"a note held for it","by":"operator","session":"11111111-1111-4111-8111-111111111111","minutes":12,"class":"full"}
{"schema":2,"machine":"box","seq":5,"at":"2026-11-02T10:00:00Z","project":"acme","agent":"builder-2","action":"closed","reason":"closed: its process had exited","by":"operator","exit":0,"class":"full","region":"eu","tenant":"acme-bank"}
{"schema":2,"machine":"box","seq":6,"at":"2026-11-02T10:05:00Z","project":"acme","agent":"reviewer","action":"refused","reason":"phase: paused holds every start","by":"hub","class":"full"}
LINES
```
