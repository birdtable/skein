package contract

import (
	"encoding/json"
	"testing"
)

// skein's overhead budget defaults to its
// two placeholders, 0.03 of tokens and 300 ms at the hook's p99.
//
// What it costs when this fails: the view measures skein against a budget
// nobody wrote down.
func TestOverheadDefaults(t *testing.T) {
	d := Defaults()
	if d.TokensShare != 0.03 {
		t.Errorf("tokens_share = %v, want 0.03", d.TokensShare)
	}
	if d.HookMsP99 != 300 {
		t.Errorf("hook_ms_p99 = %d, want 300", d.HookMsP99)
	}
	b, err := json.Marshal(d)
	if err != nil || string(b) != `{"tokens_share":0.03,"hook_ms_p99":300}` {
		t.Errorf("as JSON: %s, %v; want its keys", b, err)
	}
}
