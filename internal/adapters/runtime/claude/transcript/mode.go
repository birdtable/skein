package transcript

import "path/filepath"

// Folders are the folders an agent working in dir keeps its transcripts
// in, under each config home in homes: dir as written and with its links
// followed, and the folder of transcript, the one its binding names, where
// that is not "".
func Folders(homes []string, dir, transcript string) []string {
	var out []string
	resolved, err := filepath.EvalSymlinks(dir)
	for _, home := range homes {
		out = append(out, Dir(home, dir))
		if err == nil && resolved != dir {
			out = append(out, Dir(home, resolved))
		}
	}
	if transcript != "" {
		out = append(out, filepath.Dir(transcript))
	}
	return out
}

// Mode is the permission mode session was last seen in, read off its own
// transcript in dirs: what a session started outside skein runs in. Its
// tail is read first, and the whole file where the tail stops short of a
// prompt line. unread says why mode is "", never a guess.
func Mode(dirs []string, session string) (mode, unread string) {
	if session == "" {
		return "", "no session id"
	}
	mains, _, err := List(dirs)
	for _, f := range mains {
		if filepath.Base(f.Path) != session+".jsonl" {
			continue
		}
		mode, rerr := modeOf(f.Path)
		switch {
		case rerr != nil:
			return "", "its transcript could not be read"
		case mode == "":
			return "", "its transcript names no permission mode"
		}
		return mode, ""
	}
	if err != nil {
		return "", "its transcripts' folder could not be listed"
	}
	return "", "no transcript of session " + session
}

// modeOf is the newest permission mode in the transcript at path: from its
// tail where that answers, else from the whole file.
func modeOf(path string) (string, error) {
	t, err := ReadTail(path, true)
	if err != nil || t.Done {
		return t.Mode, err
	}
	f, err := NewCache().Read(path)
	if err != nil {
		return "", err
	}
	return f.Mode, nil
}
