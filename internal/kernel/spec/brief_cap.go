package spec

// BriefMax is the most characters the SessionStart brief may hold. Claude
// passes additionalContext of up to 10,000 characters as it is, and past
// that writes it to a file and passes a 2,000-character preview (hooks, "Add
// context for Claude"), so the brief stays under it with room for the JSON
// around it. A roster's [brief] max_chars caps it lower; unset, it is this.
const BriefMax = 9_500
