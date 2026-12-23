package words

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
)

// A ReasonCode is a decision's reason as the record stores it: a code, never
// text (decisions.reason). The codes are the checks on a start and the
// hook's guards; a sentence no code's wording matches is LegacyPrefix and
// the first 12 hex of its sha256, so a feeder stores a code for every
// line, and the same sentence is always the same code.
type ReasonCode string

// The codes, a start's checks in the order they run, then the hook's guards.
const (
	ReasonCap        ReasonCode = "cap"
	ReasonShare      ReasonCode = "share"
	ReasonKindMax    ReasonCode = "kind_max"
	ReasonPhase      ReasonCode = "phase"
	ReasonMachineCap ReasonCode = "machine_cap"
	ReasonMemory     ReasonCode = "memory"
	ReasonDisk       ReasonCode = "disk"
	ReasonAccount    ReasonCode = "account"
	ReasonHolder     ReasonCode = "holder"
	ReasonSetup      ReasonCode = "setup"
	ReasonGateDeny   ReasonCode = "gate_deny"
	ReasonAskDeny    ReasonCode = "ask_deny"
	ReasonRateDeny   ReasonCode = "rate_deny"
	ReasonHeld       ReasonCode = "held"
	// ReasonKillDeny is the kill guard's: a pattern kill, pkill or killall,
	// denied with the job stop that ends one's own runs (internal/hook).
	ReasonKillDeny ReasonCode = "kill_deny"
	// ReasonHeavySlotDeny is the heavy-job slot's: a command a machine.toml
	// job names, denied with the wrapper that queues it (internal/jobs).
	ReasonHeavySlotDeny ReasonCode = "heavy_slot_deny"
	// ReasonLandDeny is the landing rule's: a push to the default branch
	// held, or recorded, for want of an E2E proof of its tree, or because
	// what the rule reads could not be read (internal/domain/guard's Land).
	ReasonLandDeny ReasonCode = "land_deny"
)

// ReasonCodes are all of them.
var ReasonCodes = []ReasonCode{ReasonCap, ReasonShare, ReasonKindMax, ReasonPhase, ReasonMachineCap, ReasonMemory,
	ReasonDisk, ReasonAccount, ReasonHolder, ReasonSetup, ReasonGateDeny, ReasonAskDeny, ReasonRateDeny, ReasonHeld,
	ReasonKillDeny, ReasonHeavySlotDeny, ReasonLandDeny}

// LegacyPrefix begins the code of a sentence no wording matches.
const LegacyPrefix = "legacy:"

// legacyLen is how many hex digits of the digest a legacy code keeps.
const legacyLen = 12

// A wording is how today's guards word one code's refusals: the sentences
// internal/domain/guard and internal/hook build, each pattern anchored, a
// value they fill in matched loosely. The first that matches is the code,
// so the narrow ones come first.
type wording struct {
	code ReasonCode
	re   *regexp.Regexp
}

func worded(code ReasonCode, patterns ...string) []wording {
	out := make([]wording, len(patterns))
	for i, p := range patterns {
		out[i] = wording{code, regexp.MustCompile(`(?s)` + p)}
	}
	return out
}

// wordings, the hook's guards first: their sentences carry the roster's or
// an error's words, which could read like a start check's.
var wordings = slices.Concat(
	// The landing rule's two sentences open like the gate's, so they come first.
	worded(ReasonLandDeny, `^skein gate: could not tell whether this push lands a tree with a verdict, so it `,
		`^skein gate: this push lands tree \S+ \(commit \S+\) on .+, and no E2E proof of it is in the run logs: `),
	worded(ReasonGateDeny, `^skein gate: `),
	worded(ReasonAskDeny, `\(skein: (?:the hook's payload could not be read, so the question is refused: |the roster could not be read, and an unread phase may be unattended: |the phase could not be read, and an unread phase may be unattended: |phase \S+, ).*\)$`),
	worded(ReasonRateDeny, `^batch it: one message per checkpoint\. You sent .+ \d+ messages in the last `,
		`^stopped: you sent .+ \d+ messages in the last .+, and \d+ is the ceiling`),
	worded(ReasonKillDeny, `^skein: the roster denies Bash\(.+\): \S+ ends every process on the machine that answers to it`),
	worded(ReasonHeavySlotDeny, `^skein: .+ takes the machine's slot itself\. Run it bare, without `,
		`^skein: this line can't be read as a shell line \(.+\), so its text is matched, and this in it is held for `,
		`^skein: .+ reads its script where the hook can't see it `,
		`^skein: .+ needs (?:the machine's \S+ slot \(machine\.toml \[jobs\.|a slot of the machine's \S+ pool \(machine\.toml \[pools\.)`),
	worded(ReasonHolder, `^held: session \S+ is already held by `, `^who holds session \S+: .+$`),
	worded(ReasonSetup, `^setup failed: .+$`, `^\S+'s setup record: .+$`),
	worded(ReasonHeld, `^held for \S+[;:,] `),
	// noFleet's two are the cap's: the cap is asked first, and the plan
	// records the first refusal.
	worded(ReasonCap, `^cap \d+ reached \(\d+ running\)$`, `^the (?:project|fleet)'s cap is -?\d+, and skein\.toml must give one of at least 1$`,
		`^what runs was not counted$`, `^what runs could not be counted: .+$`),
	worded(ReasonShare, `^team .+ is not in skein\.toml's \[teams\]$`, `^team .+'s share \S+ of cap \d+ is \d+, and \d+ run$`),
	worded(ReasonKindMax, `^kind .+ runs \d+ of its max \d+$`),
	worded(ReasonPhase, `^the phase could not be read: .+$`, `^phase ".*" has no \[states\..*\] table in skein\.toml, so what it allows is not known$`,
		`^phase .+ allows no .+$`),
	worded(ReasonMachineCap, `^the machine's sessions were not counted$`, `^the machine's sessions could not be counted: .+$`, `^machine cap \d+ reached \(.*\)$`,
		`^the machine's cap could not be derived: .+$`, `^machine cap \d+: other fleets' floors keep \d+ of its places, and -?\d+ are free \(.*\)$`),
	worded(ReasonMemory, `^the machine's memory reader is missing$`, `^pressure: the system's memory pressure could not be read$`,
		`^swap_used: swap in use could not be read$`, `^available: what is available could not be read$`, `^memory: .+$`),
	worded(ReasonDisk, `^the machine's disk reader is missing$`, `^disk below floor: .+$`, `^disk: .+$`),
	worded(ReasonAccount, `^limit, until .+ window resets\): .+ is at \d+% of its .+ limit, and `, `^which account .+ runs on: .+$`,
		`^.+'s usage was read .+ ago, more than .+$`, `^.+ is at \d+% of its .+ limit, and its reset was not read$`,
		`^.+: (?:the switcher has not read its usage|a window was not read)$`, `^no account reader is wired$`),
)

// ReasonOf is the code for a refusal's sentence: the code whose wording
// matches it, else Legacy(sentence). An empty sentence is no reason, "".
func ReasonOf(sentence string) ReasonCode {
	if sentence == "" {
		return ""
	}
	for _, w := range wordings {
		if w.re.MatchString(sentence) {
			return w.code
		}
	}
	return Legacy(sentence)
}

// Legacy is the code of a sentence no wording matches: LegacyPrefix and
// the first 12 hex of the sha256 of the sentence exactly as written,
// nothing trimmed.
func Legacy(sentence string) ReasonCode {
	sum := sha256.Sum256([]byte(sentence))
	return ReasonCode(LegacyPrefix + hex.EncodeToString(sum[:])[:legacyLen])
}

// ReasonOK is whether code is a listed code or a legacy one.
func ReasonOK(code string) bool {
	if hexes, ok := strings.CutPrefix(code, LegacyPrefix); ok {
		_, err := hex.DecodeString(hexes)
		return len(hexes) == legacyLen && err == nil && strings.ToLower(hexes) == hexes
	}
	return slices.Contains(ReasonCodes, ReasonCode(code))
}

// An Origin is what started a step (12.2 steps.origin). The runtime's own
// are kept verbatim; the ones skein writes itself are listed here, and a
// repo test refuses an origin literal anywhere else in the engine.
type Origin string

// OriginUnsplit is the step of a whole run that no prompt split: the
// whole-run step marker.
const OriginUnsplit Origin = "unsplit"

// OriginUnknown is a prompt whose transcript names no origin: the
// transcript reader writes it rather than leave the column empty.
const OriginUnknown Origin = "unknown"

// OriginUser is a prompt a person typed, as a reader writes it for a
// runtime whose transcript marks a user's turn but names no origin of its
// own.
const OriginUser Origin = "user"

// Origins are skein's own.
func Origins() []Origin { return []Origin{OriginUnsplit, OriginUnknown, OriginUser} }
