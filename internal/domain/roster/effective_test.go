package roster

import "testing"

// An agent's message limit is its own where a level sets one, and the
// default where none does.
func TestAMessageLimitIsItsOwnOrTheDefault(t *testing.T) {
	t.Parallel()
	if (Effective{}).MessageLimit() != DefaultMessageMax || (Effective{MessageMax: 3}).MessageLimit() != 3 {
		t.Error("MessageLimit")
	}
}
