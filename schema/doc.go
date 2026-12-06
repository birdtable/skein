// Package schema is the record schema: skein's one public schema, defined
// once for every SQL dialect and every generator that later reads it. It
// is a package of skein's one module, not a module of its own, and it
// imports the standard library and its own packages alone,
// never skein's internal/ (TestNoImports, and the layers test in
// internal/tooling/repo). Its tables are declared in schema/record;
// nothing is generated from them.
package schema
