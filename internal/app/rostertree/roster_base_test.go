package rostertree

// base and builder are a roster's top keys and one [[agent]] block, which
// the tests of what ParseRoster reads build their files from.
const base = `fleet    = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 2
`

const builder = `
[[agent]]
name     = "builder"
role     = "builder"
repo     = "acme/shop"
worktree = "builder"
`
