# Templates: a roster to start from

## The layout

    <name>/
      template.toml      the manifest, below
      skein.toml         the roster: the agents, their kinds and their caps
      README.md          what the template is for, in plain words
      kinds/<kind>.toml  a kind's file, and kinds/<kind>.md its instructions
      agents/<agent>.toml  an agent's file, and agents/<agent>.md its instructions
      cards/<card>.md    the cards a lead hands its agents

`skein.toml` is required; the README is expected; `kinds/`, `agents/` and `cards/` hold
only what the roster uses. A file anywhere else is not part of a template, and the manifest
refuses it.

## The manifest

`template.toml` at the folder's root:

| key | value |
| --- | --- |
| `name` | the folder's name: lower-case words joined by hyphens |
| `version` | the template's own version, `X.Y.Z`; its tag is `<name>/vX.Y.Z` |
| `requires_skein` | the oldest skein that reads it, `>=X.Y.Z` |
| `[[files]]` | each file but the manifest: `path` in the layout above, `sha256` of its bytes in lower-case hex |

A key the format does not have is refused and named, with the key it may have meant, as
`skein.toml`'s keys are: a typo read as the default is the failure a check exists to rule
out. A path twice, a path outside the layout, a digest that is not sha256 and a manifest
with no `skein.toml` are refused too.

A sample, which `TestManifestSample` parses as it stands here:

```toml
name = "small-team"
version = "1.0.0"
requires_skein = ">=0.3.0"

[[files]]
path = "skein.toml"
sha256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

[[files]]
path = "README.md"
sha256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

[[files]]
path = "kinds/builder.toml"
sha256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

[[files]]
path = "agents/hub.md"
sha256 = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"

[[files]]
path = "cards/standdown.md"
sha256 = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
```

## The rules

- **A template names no project** (R7). Its roster says `project = "<project>"` and its
  files name agents by role, `hub`, `builder-1`; people, machines and repos come from the
  project that takes it.
