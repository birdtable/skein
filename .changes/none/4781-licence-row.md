The repo-checks member's licence row names the paths the licence tests read, so a push that changes only a repo test or a workflow no longer runs them; nothing a person running skein would notice.

budget repo-checks: its 10 s limit was the time of a build and run of tooling/repo's tests with the licences left out, which takes 25 to 44 s a push at load 12 to 13, and 73 s when the gate's own tests run too.
budget tier-pre-push: the branch push's wall time takes the operator's 60 s push budget, since its longest member, repo-checks, takes 45 s.
