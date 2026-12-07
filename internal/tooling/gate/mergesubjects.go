package main

import (
	"bufio"
	"io"
	"regexp"
	"strings"
)

// agentBranch is a merge subject that names an agent's branch, as git writes one by default:
// "Merge branch 'main' into skein/<seat>-<work>", or the branch merged in, quoted, with or
// without origin/ before it.
var agentBranch = regexp.MustCompile(`\binto skein/|'(?:origin/)?skein/`)

// mergeSubjects reads "<commit> <subject>" lines, one for each merge a push carries that no
// origin ref holds yet, and refuses each whose subject names an agent's branch, by its commit
// and never by the words it matched, which a public log would publish again. A public repo's
// history keeps the subject for good, so the merge is made again with a neutral one.
func mergeSubjects(r io.Reader, o, e *lines) int {
	bad, s := 0, bufio.NewScanner(r)
	for s.Scan() {
		commit, subject, _ := strings.Cut(s.Text(), " ")
		if agentBranch.MatchString(subject) {
			o.f("merge-subjects: merge %s names an agent's branch in its subject: make it again with a neutral one, git merge --no-ff -m \"merge main\"\n", commit)
			bad++
		}
	}
	if err := s.Err(); err != nil {
		e.f("merge-subjects: %v\n", err)
		return 1
	}
	if bad > 0 {
		return 1
	}
	return 0
}
