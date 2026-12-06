# What changed

What changed in each release of skein, newest first, in plain words. A release is a tag on
main made by `make release`, built from that tag. Below 1.0, a feature raises the minor
number (v0.2.0) and a fix the patch number (v0.1.1). `skein version` says which one is
running, and a build no release reaches calls itself `v0.0.0-<commit>`.

Each change writes its own line in plain words as it is made (a change file, `changie new`),
and `make release` gathers them into the version's entry before the tag is made: what a
person running skein would notice, not the commit log.
