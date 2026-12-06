# How a configuration version is identified

![Six kinds of part, config, instruction, runtime, model, skein and machine, feed one hash. Their canonical form is hashed with sha256, and the first 16 hex characters are the id. Two ids are made this way: config_version and roster_version.](config-version.svg)

A configuration version is an id for exactly what an agent ran under. It is the first 16
hex characters of the sha256 of the parts' canonical form. The same configuration on two
machines is one version, because paths are left out and digests kept in.

## The six kinds of part

The kinds with a source today, in the order
[`parts.go`](../../internal/domain/roster/internal/version/parts.go) names them.

| Kind        | What the part holds                                                                  |
| ----------- | ------------------------------------------------------------------------------------ |
| config      | The effective config's values, as the digest of their JSON.                          |
| instruction | Each instruction file by its level and digest. Its path is never part of the id.     |
| runtime     | The agent CLI by its name and version. A version that could not be read is `unread`. |
| model       | The model.                                                                           |
| skein       | skein's own version.                                                                 |
| machine     | The digest of the machine's profile.                                                 |

## The empty part

A runtime version that could not be read is hashed as the word `unread`. An unread version is
never the id of a read one.

## The two ids

Each id is the first 16 hex characters of the sha256 of a canonical form, made by
[`ids.go`](../../internal/domain/roster/internal/version/ids/ids.go).

| Id                 | Over what                                                                              | Answers                               |
| ------------------ | -------------------------------------------------------------------------------------- | ------------------------------------- |
| `config_version`   | One agent's parts, all six kinds.                                                      | What exactly did builder-2 run under? |
| `roster_version`   | Every agent by its name and `config_version`.                                          | Did the fleet change?                 |

`roster_version` keeps each agent's name, so two agents of one configuration are two parts,
and a roster that adds an agent has another id. The order the agents come in does not change it.

## The commit beside the id

A start keeps its version in `config/<config_version>.json`, and with it `rosterCommit`. This
is the roster clone's last commit to `skein.toml`, `skein.md`, `kinds/` and `agents/`, read at
the clone's HEAD (#1983). The commit is not in any id, so the same files on another commit are
the same version. The field holds `uncommitted` when one of those files is changed, staged or
new since that commit, since the commit then does not hold what the start read. It holds
`unread` when git could not be read. It is never empty, and a reviewed-change check treats both
words as not reviewed.

## Keeping the figure true

The figure is drawn by hand. When a kind of part is added or renamed in `parts.go`, or an id
in `ids.go`, change the figure and this page in the same commit.
