package retired

import (
	"regexp"
	"slices"
	"strings"
)

// A rule names a command as it was typed when the rule was written. The
// harness matches the text, so a deny of "skein stop" stops nothing once the
// command is "skein agent stop". Denied is what the rule has to say as well.

const (
	star        = "*"
	fleetFlag   = "--fleet"
	projectFlag = "--project"
)

var (
	ruleShape = regexp.MustCompile(`^\s*(\w+)\((.*)\)\s*$`)
	// typedAt is where a rule's text types skein, up to the words after it.
	typedAt = regexp.MustCompile(`(?i)(?:^|[^\w.-])skein(?:\.exe)?(?:[ \t]+|\*)`)
)

// Denied is the rules that deny under its 0.6 names what rule, a deny rule as
// "Bash(skein stop*)", denies under names 0.6 retires, in the table's order:
// "Bash(skein agent stop*)" and "Bash(skein fleet stop*)". It is empty for a
// rule that names nothing retired, or that covers the new names as it is. It
// is for a deny alone: an allow rule given a new name is a right nobody gave.
func Denied(rule string) []string {
	m := ruleShape.FindStringSubmatch(rule)
	if m == nil {
		return nil
	}
	body := strings.TrimSpace(m[2])
	if p, ok := strings.CutSuffix(body, ":*"); ok { // the harness's other way to write a prefix
		body = p + star
	}
	found := []string{today(body)}
	for _, at := range typedAt.FindAllStringIndex(body, -1) {
		head, tail := body[:at[1]], body[at[1]:]
		if h, ok := strings.CutSuffix(head, star); ok {
			head, tail = h+" ", star+tail
		}
		for _, now := range renamedTail(strings.Fields(tail)) {
			found = append(found, today(head+now))
		}
	}
	var out []string
	for _, f := range found {
		if covers(body, f) || slices.ContainsFunc(out, func(o string) bool { return covers(o, f) }) {
			continue
		}
		out = append(slices.DeleteFunc(out, func(o string) bool { return covers(f, o) }), f)
	}
	for i, o := range out {
		out[i] = m[1] + "(" + o + ")"
	}
	return out
}

// today is text with the flag and the variables any command took under
// their 0.6 names.
func today(text string) string {
	for _, r := range rows {
		if r.Kind == Env {
			text = strings.ReplaceAll(text, r.Old, r.New)
		}
	}
	words := strings.Split(text, " ")
	for i, w := range words {
		if rest, ok := strings.CutPrefix(w, projectFlag); ok && (rest == "" || strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, star)) {
			words[i] = fleetFlag + rest
		}
	}
	return strings.Join(words, " ")
}

// renamedTail is each 0.6 form of what words, a rule's words after skein,
// match.
func renamedTail(words []string) []string {
	var before []string
	for len(words) > 0 && (strings.HasPrefix(words[0], projectFlag) || strings.HasPrefix(words[0], fleetFlag)) {
		n := 1
		if !strings.Contains(words[0], "=") {
			n = min(2, len(words))
		}
		before = append(before, words[:n]...)
		words = words[n:]
	}
	head := strings.Join(append(before, ""), " ")
	var out []string
	for _, r := range rows {
		if r.Kind != Command && (r.Kind != Flag || strings.HasPrefix(r.Old, "-")) {
			continue
		}
		h, ok := match(strings.Fields(r.Old), words)
		if !ok {
			continue
		}
		for _, now := range []string{r.New, r.Also} {
			for _, f := range h.forms(now) {
				out = append(out, head+f)
			}
		}
	}
	return out
}

// held is what is left of a rule's words once a retired form is taken off.
type held struct {
	names map[string]string // what each <word> of the form was
	rest  string            // the text after the form, glued on: "*", " *", " web*"
	flag  int               // where in rest the form's flag stood, -1 for nowhere
	value string            // what the flag's word held after it: "", "*", "=x"
	one   bool              // rest opens with a word that names one thing
}

// match is whether the rule's words match old, a retired form's, and what is
// left of them. A rule that ends in * matches every form its words begin.
func match(old, words []string) (held, bool) {
	h := held{names: map[string]string{}, flag: -1}
	if len(words) == 0 {
		return h, false
	}
	open := strings.HasSuffix(words[len(words)-1], star)
	words = slices.Clone(words)
	i, glue := 0, ""
	for _, o := range old {
		switch {
		case strings.HasPrefix(o, "-"):
			left, found := h.takeFlag(o, words, i, glue)
			if !found && !open {
				return h, false
			}
			words = left
		case i == len(words):
			if !open {
				return h, false
			}
		case strings.HasPrefix(o, "<"):
			if strings.HasPrefix(words[i], "-") {
				return h, false
			}
			h.names[o] = words[i]
			i++
		case covers(words[i], o):
			glue = ""
			if strings.HasSuffix(words[i], star) {
				glue = star
			}
			i++
		default:
			return h, false
		}
	}
	h.rest = glue
	if i < len(words) {
		h.rest += " " + strings.Join(words[i:], " ")
		h.one = !strings.HasPrefix(words[i], "-") && !strings.HasPrefix(words[i], star)
	}
	return h, true
}

// takeFlag is words without the one from i on that is the form's flag o, and
// whether there is one. h keeps where it stood, after glue, and its value.
func (h *held) takeFlag(o string, words []string, i int, glue string) ([]string, bool) {
	at := slices.IndexFunc(words[i:], func(w string) bool {
		name, _, _ := strings.Cut(w, "=")
		return strings.HasPrefix(w, "-") && covers(name, o)
	})
	if at < 0 {
		return words, false
	}
	h.flag = len(glue)
	for _, w := range words[i : i+at] {
		h.flag += len(" " + w)
	}
	value, whole := strings.CutPrefix(words[i+at], o)
	if !whole { // --al*
		value = star
	}
	h.value = value
	return slices.Delete(words, i+at, i+at+1), true
}

// forms is now, a 0.6 form, with what h holds after it.
func (h held) forms(now string) []string {
	if now == "" {
		return nil
	}
	words, rest := strings.Fields(now), h.rest
	for name, was := range h.names {
		if i := slices.Index(words, name); i >= 0 {
			words[i] = was
		} else {
			rest = star // the name goes elsewhere now, so the rule holds every one
		}
	}
	words = slices.DeleteFunc(words, func(w string) bool { return strings.HasPrefix(w, "<") })
	flag := ""
	if last := words[len(words)-1]; strings.HasPrefix(last, "-") {
		flag, words = last, words[:len(words)-1]
	}
	cmd := strings.Join(words, " ")
	switch {
	case words[0] == fleetNoun && h.one && h.flag < 0:
		return nil // a rule on one agent is none on the whole fleet
	case h.flag >= 0 && len(rest) >= h.flag && flag != "":
		return []string{cmd + rest[:h.flag] + " " + flag + h.value + rest[h.flag:]}
	case h.flag >= 0 && rest == "" && h.value != "":
		rest = star
	case flag != "" && rest == "":
		return []string{cmd + " " + flag}
	case flag != "":
		after := strings.TrimSuffix(strings.TrimPrefix(rest, star), " ")
		if after == "" {
			after = " " + star
		}
		if !strings.HasSuffix(after, star) {
			after += star
		}
		return []string{cmd + " " + flag + rest, cmd + after + " " + flag + star}
	}
	if len(words) > 1 {
		return []string{cmd + rest}
	}
	// a noun alone lists, and its verbs are other commands
	if rest == star || rest == " "+star {
		return []string{cmd, cmd + " -" + star, cmd + " list" + star}
	}
	return []string{cmd + strings.TrimPrefix(rest, star), cmd + " list" + rest}
}

// covers is whether pattern, a rule's, matches text, where * is any run of
// characters. With another pattern for text it is whether pattern matches all
// that one does.
func covers(pattern, text string) bool {
	parts := strings.Split(pattern, star)
	rest, ok := strings.CutPrefix(text, parts[0])
	if !ok || len(parts) == 1 {
		return ok && rest == ""
	}
	for _, p := range parts[1 : len(parts)-1] {
		_, after, found := strings.Cut(rest, p)
		if !found {
			return false
		}
		rest = after
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}
