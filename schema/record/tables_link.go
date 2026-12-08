package record

// What a fleet keeps of the link between its Orchestrator and the Hosts of
// its machines: each machine that holds its agents and how it is reached
// (fleet_hosts), each message for an agent until it is delivered
// (deliveries), both the Orchestrator's, and what a Host holds for the
// Orchestrator until the link is back (outbox) and for an agent on its own
// machine until its session takes it (inbox), the Host's. Each is a live
// table of the fleet's database, written over as it changes.

// Their column defaults: a delivery's tries, and a note that is not quiet.
var (
	linkZero = "0" //nolint:gochecknoglobals // a column default, which the table takes by its address
	linkOff  = "0" //nolint:gochecknoglobals // a column default, which the table takes by its address
)

// init registers fleet_hosts, deliveries, outbox and inbox, as registry.go asks of
// each table's file. Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "fleet_hosts", Kind: Live, PrimaryKey: []string{"project", "machine"},
		Note: "one machine that holds a fleet's agents, with its role and what the versioning rules need",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "machine", Type: Text},
			{Name: "role", Type: Text, Check: "role IN ('orchestrates', 'hosts')"},
			{Name: "skein_version", Type: Text, Note: "the skein release on that machine"},
			{Name: "protocol_version", Type: Integer, Check: "protocol_version > 0", Note: "the message version it speaks"},
			{Name: "link", Type: Text, Check: "link IN ('ssh', 'tailnet', 'server')", Note: "how the machine is reached"},
			{Name: "last_seen_at", Type: Time, Note: "the last message from that machine"},
		},
	})
	Register(Table{
		Name: "deliveries", Kind: Live, PrimaryKey: []string{"project", "action_id", "to_agent"},
		Note: "one message for one receiving agent, until it is delivered: a route for a message to another machine",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "action_id", Type: Text, Note: "the message"},
			{Name: "to_agent", Type: Text, Note: "the receiving agent"},
			{Name: "to_machine", Type: Text, Nullable: true, Note: "where that agent runs now"},
			{Name: "state", Type: Text, Check: "state IN ('waiting', 'delivered', 'held')"},
			{Name: "attempts", Type: Integer, Default: &linkZero, Check: "attempts >= 0", Note: "tries so far"},
			{Name: "next_try_at", Type: Time, Nullable: true, Note: "when to try again"},
		},
	})
	Register(Table{
		Name: "outbox", Kind: Live, PrimaryKey: []string{"project", "id"},
		Note: "one message a Host holds for an agent on another machine, until the Orchestrator has it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "id", Type: Text, Note: "the message's id"},
			{Name: "machine", Type: Text, Note: "the machine the receiving agent runs on"},
			{Name: "from_agent", Type: Text},
			{Name: "to_agent", Type: Text},
			{Name: "text", Type: Text},
			{Name: "thread", Type: Text, Nullable: true, Note: "a work item"},
			{Name: "ticket", Type: Text, Nullable: true, Note: "the ticket a later note on it replaces this one by"},
			{Name: "at", Type: Time, Note: "when it was sent, which orders the outbox"},
		},
	})
	Register(Table{
		Name: "inbox", Kind: Live, PrimaryKey: []string{"project", "machine", "agent", "id"},
		Note: "one note a Host holds for an agent on its machine, held until the agent's session has taken it and kept after, marked; only the Host writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "machine", Type: Text, Note: "the machine whose Host keeps it"},
			{Name: "agent", Type: Text, Note: "the receiving agent"},
			{Name: "id", Type: Text, Note: "the note's id"},
			{Name: "from_agent", Type: Text, Note: "who sent it, or skein for its own notes"},
			{Name: "text", Type: Text, Note: "the whole note; a long one is cut to a pointer as it is delivered"},
			{Name: "quiet", Type: Bool, Default: &linkOff, Note: "told with the notes that wake the agent, and waking nothing itself"},
			{Name: "ticket", Type: Text, Nullable: true, Note: "the ticket it is about"},
			{Name: "seen", Type: Text, Nullable: true, Note: "that ticket's state when it was sent"},
			{Name: "hold", Type: Text, Nullable: true, Note: "the focus length it waits under while the operator is focused on the agent"},
			{Name: "seq", Type: Integer, Note: "the agent's note mark, which orders the inbox: the greatest of its last plus one and the writer's clock in microseconds, so a mark, never a count to sum or subtract"},
			{Name: "at", Type: Time, Note: "when it was sent"},
			{Name: "handed_at", Type: Time, Nullable: true, Note: "when a delivery first handed it out, not yet confirmed as taken"},
			{Name: "taken_at", Type: Time, Nullable: true, Note: "when it left the inbox, taken by the agent's session or dropped unread; the row and its text stay, and the inbox no longer reads it"},
			{Name: "dropped_why", Type: Text, Nullable: true, Note: "why it was dropped unread, as the ledger's drop line says; null for a note the session took"},
		},
	})
}
