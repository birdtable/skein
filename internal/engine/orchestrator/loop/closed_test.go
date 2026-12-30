package loop

import "testing"

// A close hands its prune over only while a loop of its fleet runs, one ended
// loop among two included; what no round came to waits for the next loop, and
// an agent closed twice is pruned once, as it was closed last.
func TestAClosesPruneIsHandedToALoopThatRuns(t *testing.T) {
	t.Parallel()
	const project = "handed-over"
	hand := func(name, session string) bool {
		return HandClosed(project, Stopping{Name: name, Session: session}, nil)
	}
	if hand("builder", "a") || NextClosed(project) != nil {
		t.Fatal("a close was kept for rounds, and none run")
	}
	old, newer := TakeClosed(project), TakeClosed(project)
	old()
	old() // ended once, however often it is said
	if !hand("builder", "a") || !hand("helper", "b") || !hand("builder", "c") {
		t.Fatal("a loop runs, and a close kept its own prune")
	}
	newer()
	if hand("late", "d") {
		t.Error("a close was handed over once the last loop ended")
	}
	var got []string
	for h := NextClosed(project); h != nil; h = NextClosed(project) {
		got = append(got, h.Name+" "+h.Session)
		h.Done()
	}
	if len(got) != 2 || got[0] != "helper b" || got[1] != "builder c" {
		t.Errorf("handed over: %q", got)
	}
}
