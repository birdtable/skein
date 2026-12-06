package gate

// commitShort are git commit's short flags, each with whether it takes a
// value: a value-taking letter's value is the rest of its word, attached
// (-mmsg, -uno, -Skey) or the next word.
var commitShort = map[byte]bool{ //nolint:gochecknoglobals // a fixed table, read only
	'a': false, 'e': false, 'h': false, 'i': false, 'n': false, 'o': false,
	'p': false, 'q': false, 's': false, 'v': false, 'z': false,
	'C': true, 'F': true, 'S': true, 'c': true, 'm': true, 't': true, 'u': true,
}

// commitLong are git commit's long options whose value, given without =, is the next word.
// A long option written another way, as an abbreviation, is not read as taking one, so the
// word after it is read as an option, and a flag there is held, closed (R9). The options whose
// value is only ever attached (--untracked-files, --gpg-sign) are not here.
var commitLong = map[string]bool{ //nolint:gochecknoglobals // a fixed table, read only
	"message": true, "file": true, "author": true, "date": true, "cleanup": true,
	"reuse-message": true, "reedit-message": true, "fixup": true, "squash": true,
	"template": true, "trailer": true, "pathspec-from-file": true,
}
