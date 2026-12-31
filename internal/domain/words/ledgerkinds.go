package words

import "strings"

// A LedgerKind is one action word a ledger line carries (12.2 ledger,
// action: open) and the release of skein that first wrote it, "" for one
// this build does not write.
type LedgerKind struct {
	Kind  string
	Since string
}

// The releases that first carried a kind.
const (
	rel010 = "v0.1.0"
	rel013 = "v0.1.3"
	rel017 = "v0.1.7"
	rel022 = "v0.2.2"
	rel030 = "v0.3.0"
	rel040 = "v0.4.0"
	rel041 = "v0.4.1"
	rel043 = "v0.4.3"
	rel048 = "v0.4.8"
	rel050 = "v0.5.0"
	rel052 = "v0.5.2"
	rel071 = "v0.7.1"
	rel080 = "v0.8.0"
)

// LedgerKinds are skein's own action words, the ones it writes today with
// the release that first carried each, then the ones a line may carry that
// this build does not write, with no release. The set is open: a kind not listed here is a
// namespaced one, such as acme.reconciled (KindOK). It is data, so the docs
// and the verifier's help read it.
var LedgerKinds = []LedgerKind{
	{"started", rel010},
	{"resumed", rel010},
	{"queued", rel010},
	{"refused", rel010},
	{"expired", rel010},
	{"standdown requested", rel010},
	{"refused stop", rel010},
	{"closed", rel010},
	{"parked", rel010},
	{"watch", rel010},
	{"failed", rel010},
	{"adopted", rel010},
	{"sent", rel010},
	{"with-you", rel013},
	{"dropped", rel013},
	{"last answer", rel013},
	{"cloned", rel013},
	{"worktree", rel013},
	{"included", rel013},
	{"blocked", rel013},
	{"fast-forwarded", rel017},
	{"armed", rel022},
	{"job taken", rel030},
	{"hook-notice", rel030},
	{"out-of-chain", rel030},
	{"gap", rel040},
	{"orchestrator", rel040},
	{"given", rel040},
	{"budget.warned", rel040},
	{"swept", rel040},
	{"compacted", rel041},
	{"bare-repaired", rel043},
	{"relinked", rel048},
	{"probe.failed", rel050},
	{"probe.unread", rel050},
	{"note left held", rel048},
	{"rested", rel050},
	{"event missed", rel050},
	{"unlinked", rel052},
	{"exported", rel071},
	{"write granted", rel080},
	// Kinds a line may carry that this build does not write.
	{"tombstone", ""},
	{"decision", ""},
	{"decisions.digest", ""},
	{"brief", ""},
	{"memory.write", ""},
	{"memory.promote", ""},
	{"memory.expire", ""},
	{"memory.inject", ""},
}

// KindOK is whether a ledger line may carry kind: one of LedgerKinds, or a
// namespaced kind, a name, a dot and a word after it (acme.reconciled), so a
// team's own kind never takes one of skein's words.
func KindOK(kind string) bool {
	for _, k := range LedgerKinds {
		if k.Kind == kind {
			return true
		}
	}
	space, word, ok := strings.Cut(kind, ".")
	return ok && space != "" && word != "" && !strings.ContainsAny(kind, " \t\r\n")
}
