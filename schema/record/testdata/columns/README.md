# The columns' oracle files

Each table of the record schema has one file here, `<table>.tsv`: its columns,
copied by the ticket that adds the table, never generated from the
table's Go definition. `TestColumns` (`schema/record/columns_test.go`) holds every
registered table to its file, so "every table is created with its full column set" (12.1
principle 4) is checked against something other than the definition. The checks:

- a registered table with no file here fails;
- a column in the table and not in its file, or in its file and not in the table, fails;
- a column whose type, nullability or key position differs fails.

A file is one column per line, in any order, with four fields separated by tabs:

| field | what it holds |
|---|---|
| name | the column's name |
| type | `text`, `integer`, `real`, `blob`, `json`, `time`, `duration`, `bool`, `decimal` or `text[]`, the record schema's types |
| nullable | `yes` or `no` |
| key | its place in the primary key, from 1; `0` for a column outside it |

A line that begins with `#` is a comment, and a blank line is skipped. For example,
the `ledger`, keyed by (`machine`, `seq`), begins:

```text
# name	type	nullable	key
machine	text	no	1
seq	integer	no	2
at	integer	no	0
```

`../harness/` holds the two made-up tables `TestColumnsHarness` checks the checker
with.
