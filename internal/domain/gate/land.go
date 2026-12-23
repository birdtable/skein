package gate

import "strings"

// A Push is one refspec of a `git push`: the ref it sends and the branch it
// updates. Src is empty for a deletion.
type Push struct{ Src, Dst string }

// pushValued are the push options that take their value as the next word.
var pushValued = map[string]bool{"-o": true, "--push-option": true, "--repo": true, "--receive-pack": true, "--exec": true}

// Pushes are the refspecs of a `git push` in words, the command as Gated
// returns it, and false when the line names what it sends in a way that is not
// read here (--all, --mirror, a glob, a bare push to a remote that sets none).
// A push with no refspec returns none, ok: what it sends is the branch's own.
func Pushes(words []string) (pushes []Push, ok bool) {
	pos, ok := pushArgs(words)
	if !ok {
		return nil, false
	}
	if len(pos) < 2 {
		return nil, true
	}
	for _, spec := range pos[1:] {
		spec = strings.TrimPrefix(spec, "+")
		if strings.ContainsAny(spec, "*?[") {
			return nil, false
		}
		src, dst, found := strings.Cut(spec, ":")
		if !found {
			dst = src
		}
		pushes = append(pushes, Push{Src: src, Dst: strings.TrimPrefix(dst, "refs/heads/")})
	}
	return pushes, true
}

// PushRemote is the remote a `git push` in words names, its first word
// that is no option nor an option's value, and "" for a push that names
// none (the branch's upstream) or for words that are no push Pushes reads.
func PushRemote(words []string) string {
	pos, ok := pushArgs(words)
	if !ok || len(pos) == 0 {
		return ""
	}
	return pos[0]
}

// pushArgs are a `git push`'s words that are no option nor an option's
// value, the remote first, and false for words that are no push or a push
// that names what it sends in a way not read here (--all, --mirror).
func pushArgs(words []string) ([]string, bool) {
	if len(words) < 2 || words[0] != gitCmd || words[1] != pushCmd {
		return nil, false
	}
	var pos []string
	for i := 2; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--all" || w == "--mirror" || w == "--branches":
			return nil, false
		case pushValued[w]:
			i++
		case strings.HasPrefix(w, "-"):
		default:
			pos = append(pos, w)
		}
	}
	return pos, true
}
