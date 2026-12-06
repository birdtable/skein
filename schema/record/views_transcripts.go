package record

// transcript_register_v is where each agent's transcript lives: one row per
// session whose source is a transcript, with the machine it is on, the
// runtime and agent that wrote it, the session, the source that read it and
// the transcript's digest. It reads the path nowhere: the register says
// where a transcript is by its source, never by the path, which can name a
// person. A transcript's class and when the regulated profile copied it are
// not in the record (Refs #2565), so the view does not return them.

//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	RegisterView(View{
		Name: "transcript_register_v",
		Note: "where each agent's transcript lives: machine, runtime, agent, session, source and digest",
		SQL: `SELECT s.machine AS machine, s.runtime AS runtime, s.agent AS agent, s.id AS session,
	src.id AS source, s.transcript_digest AS transcript_digest
FROM sessions s
JOIN sources src ON src.id = s.source_id AND src.kind = 'transcript'`,
		Reads:   []string{"sessions", "sources"},
		Returns: []string{"machine", "runtime", "agent", "session", "source", "transcript_digest"},
	})
}
