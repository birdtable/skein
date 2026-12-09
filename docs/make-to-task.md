# From make to task

skein had a Makefile until it moved to task.
This page maps each target to what runs its check now. `TestTheMakeToTaskTableNamesOnlyTasksThatExist` (in
`internal/tooling/gate`) holds every row to the Taskfile.

Each `task` here is `go tool -modfile=tools/task.mod task`, the go-task the clone pins (AGENTS.md).
A gate line names one of two kinds of task:

- **A member, by `task run IDS=<member>`.** A member's own task never fails: it writes its result and
  hands it to its tier's summary, so every member of a tier runs. `task run` runs the members it
  names by themselves and exits 1 when one is red, so that is the line that proves something.
- **A tier or a person's task, by `task <name>`.** `task check`, `task verify` and the rest fail on
  their own.

A row marked *dropped* has no task. Its note says what holds its fact now, and a gate line never names it.

| make target | gate line now | note |
| --- | --- | --- |
| `make check` | `task check` | the full push's members by hand, in the check slot |
| `make check-all` | `task check` | every member, whatever the push carries |
| `make check-fast` | `task pre-push` | what a branch push runs: static checks in seconds, never a test |
| `make verify` | `task verify` | e2e's claim before a merge |
| `make test` | `task run IDS="tests tests-machine"` | the reached packages' tests; the machine readers' run uncached |
| `make test-fast` | `task run IDS=tests` | |
| `make schema` | `task run IDS=tests` | the record schema is a package of skein's one module (TestSkeinIsOneModule) |
| `make accept` | `task run IDS=accept` | |
| `make docs-tests` | `task run IDS=docs-tests` | |
| `make r7` | `task run IDS=docs-tests` | R7 over every tracked file is a docs test |
| `make race` | `task run IDS=race` | |
| `make linked-tmp` | `task run IDS=linked-tmp` | the Linux box's go tier |
| `make goldens-check` | `task run IDS=goldens-check` | |
| `make goldens` | `task goldens` | writes the golden files |
| `make lint` | `task run IDS=lint` | |
| `make lint-fast` | `task run IDS=lint` | the changed packages' new lines on a branch push |
| `make lint-install` | `task run IDS=tool-mods` | each tools modfile tidy; tools-bin copies golangci-lint |
| `make lint-counts` | `task lint-counts` | |
| `make linux` | `task run IDS=vet-cross` | build and vet for Linux, freebsd and windows |
| `make check-linux` | `task proof-go` | on the Linux box; it prints the proof line |
| `make vuln` | `task run IDS=vuln` | |
| `make mod-verify` | `task run IDS=mod-verify` | |
| `make fuzz-smoke` | `task run IDS=fuzz` | every target for 10 seconds; a line's `FUZZTIME=3s`, fuzz-smoke's own default, is dropped |
| `make fuzz` | `task run IDS=fuzz-long` | every target for a minute |
| `make secrets` | `task run IDS=secrets-history` | |
| `make armed` | `task run IDS=armed` | |
| `make cover` | `task run IDS=cover` | |
| `make build` | `task run IDS=build` | `task build` builds it for a person |
| `make page` | `task run IDS=build` | the page is built into the binary |
| `make install` | `task install` | |
| `make site` | `task run IDS=site` | |
| `make layers` | `task run IDS=layers` | |
| `make format` | `task run IDS=format-web` | |
| `make page-unit` | `task run IDS=page-unit` | |
| `make page-tests` | `task run IDS=page-tests` | |
| `make parity-stamp` | `task run IDS=parity-stamp` | |
| `make parity` | `task run IDS=parity` | |
| `make parity-run` | `task run IDS=parity` | |
| `make parity-quick` | `task parity-quick` | for iterating, never enough to merge |
| `make smoke` | `task run IDS=smoke` | |
| `make smoke-run` | `task run IDS=smoke` | |
| `make e2e-chromium` | `task run IDS=journeys-chromium` | |
| `make e2e-chromium-run` | `task run IDS=journeys-chromium` | |
| `make e2e` | `task e2e` | every journey in both engines |
| `make screens` | `task screens` | |
| `make register` | `task register` | |
| `make register-split` | `task register-split` | |
| `make deps` | `task run IDS=web-install` | it refuses a Node below 24 first (X-175) |
| `make licences` | `task run IDS=licences` | |
| `make licence` | `task run IDS=licences` | an older spelling |
| `make hookbench` | `task hookbench` | |
| `make hook-bench` | `task hookbench` | an older spelling |
| `make release` | `task release` | |
| `make release-mac` | `task release-mac` | |
| `make release-snapshot` | `task release-snapshot` | |
| `make help` | *dropped* | `task --list` |
| `make hooks` | *dropped* | `hatch hook arm`, once a clone; skein arms each agent's worktree |
| `make fmt` | *dropped* | `npm --prefix site run fmt` rewrites site/ |
| `make deps-site` | *dropped* | web-install |
| `make deps-chromium` | *dropped* | web-install, then each browser member asks `gate browsers` (X-196) |
| `make node-ok` | *dropped* | web-install's Node check (X-175) |
| `make browsers-ok` | *dropped* | each browser member asks `gate browsers` (X-196) |
| `make browsers-chromium-ok` | *dropped* | each browser member asks `gate browsers` (X-196) |
| `make print-release-steps` | *dropped* | `task --summary release-mac` |
| `make print-gitleaks-install` | *dropped* | gitleaks-bin (TestTheGitleaksPinAndItsInstallLineAgree) |
| `make goreleaser` | *dropped* | `task goreleaser-bin` fetches the pinned GoReleaser |
| `make print-goreleaser` | *dropped* | `task goreleaser-bin` |
| `make clean` | *dropped* | `git clean`, by hand |
