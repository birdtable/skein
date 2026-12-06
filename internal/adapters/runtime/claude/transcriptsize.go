package claude

// TranscriptSize is the size in bytes of session's transcript, in the home
// labelled label when it holds one, else in the first home that does. It is
// runtime.Sizer, and reads no content.
func (c *Claude) TranscriptSize(label, session string) (int64, bool) {
	found, _ := Find(c.Homes, session)
	for _, f := range found {
		if f.Home.Label == label {
			return f.Size, true
		}
	}
	if len(found) > 0 {
		return found[0].Size, true
	}
	return 0, false
}
