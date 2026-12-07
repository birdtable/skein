The hosted go test of a pull request splits the packages its change reaches into the same shards a whole-tree run uses, so its wall time is the longest package, not the sum.
