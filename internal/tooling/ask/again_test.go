package ask_test

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/ask"
)

// A typed question asked again and given the same reply ends the input. The reads are counted here, so a
// person who answers for ever fails this test and takes no memory with it.
func TestATypedQuestionAskedAgainEndsTheInput(t *testing.T) {
	t.Parallel()
	p := &ask.Person{Reply: func(string) (string, bool) { return "no", true }}
	b := make([]byte, 64)
	for read := range 3 {
		if _, err := p.Write([]byte("Type stop to go on ")); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Read(b); err != nil {
			if read != 1 {
				t.Fatalf("the input ended at read %d, want at the second: %v", read+1, err)
			}
			return
		}
	}
	t.Error("the same question was answered three times")
}

// The same typed question after another one is a new question, not a refusal.
func TestATypedQuestionMayComeAgainAfterAnother(t *testing.T) {
	t.Parallel()
	p := &ask.Person{Reply: func(string) (string, bool) { return "acme", true }}
	b := make([]byte, 64)
	for _, q := range []string{"Name ", "Go on? [y/N] ", "Name "} {
		if _, err := p.Write([]byte("\n" + q)); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Read(b); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
}

// A refused reply is followed by another one, as a person gives who read why.
func TestATypedQuestionAskedAgainTakesAnotherReply(t *testing.T) {
	t.Parallel()
	replies := []string{"Not A Name", "tidy"}
	p := &ask.Person{Reply: func(string) (string, bool) {
		got := replies[0]
		replies = replies[1:]
		return got, true
	}}
	b := make([]byte, 64)
	for _, want := range []string{"Not A Name\n", "tidy\n"} {
		if _, err := p.Write([]byte("The project's name ")); err != nil {
			t.Fatal(err)
		}
		if n, err := p.Read(b); err != nil || string(b[:n]) != want {
			t.Fatalf("read %q, %v, want %q", b[:n], err, want)
		}
	}
}
