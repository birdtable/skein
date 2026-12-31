package record

// What is so now, for one fleet or one machine: who orchestrates the
// fleet, what it still has to do and when, each agent's state, the messages
// it sent of late and the runs it waits on, who holds the machine's
// shared room, the fleets handed to its Engine and when its Engine ran.
// The sends, the room, the Engine's fleets and its runs are the machine's,
// the rest a fleet's. A row is written
// over as it changes;
// no source line stands behind it. project is the fleet's name, as the
// roster gives it; engine_fleets names those handed to the Engine and is
// no key of the rest.

// init registers fleet_orchestrator, queue, timers, agent_state, agent_shown, sends,
// ci_waits, probe_runs, app_looks, host_timers, host_queue, machine_room, account_windows, engine_fleets, projects, engine_runs and job_runs, as registry.go asks of each table's file. Their column
// names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "fleet_orchestrator", Kind: Live, PrimaryKey: []string{"project"},
		Note: "the one place that orchestrates a fleet",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "place", Type: Text, Check: "place IN ('machine', 'server')"},
			{Name: "machine", Type: Text, Nullable: true, Note: "set when a machine orchestrates"},
			{Name: "since", Type: Time, Note: "when it took over"},
			{Name: "handed_from", Type: Text, Nullable: true, Note: "the machine that orchestrated before, for a hand-over"},
			{Name: "protocol_version", Type: Integer, Check: "protocol_version > 0", Note: "the message version it speaks to its hosts"},
		},
	})
	Register(Table{
		Name: "queue", Kind: Live, PrimaryKey: []string{"project", "seq"},
		Note: "one thing a fleet still has to do: start, wake, park or send",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "seq", Type: Integer, Check: "seq >= 0", Note: "its order within the fleet"},
			{Name: "action", Type: Text, Check: "action IN ('start', 'wake', 'park', 'send')"},
			{Name: "agent", Type: Text, Note: "the agent it is for"},
			{Name: "work_item", Type: Text, Nullable: true, Note: "the item's external_id, when there is one"},
			{Name: "machine", Type: Text, Nullable: true, Note: "the machine chosen for it"},
			{Name: "not_before", Type: Time, Nullable: true, Note: "the earliest time to do it"},
			{Name: "state", Type: Text, Check: "state IN ('waiting', 'held', 'sent', 'done')",
				Note: "held: accepted by the Host of its machine, which holds it until it can run"},
			{Name: "attempts", Type: Integer, Default: new("0"), Check: "attempts >= 0", Note: "tries so far"},
			{Name: "created_at", Type: Time, Note: "when it was queued"},
		},
	})
	Register(Table{
		Name: "timers", Kind: Live, PrimaryKey: []string{"project", "name"},
		Note: "one timer of a fleet",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "name", Type: Text, Note: "the timer"},
			{Name: "every", Type: Duration, Nullable: true, Note: "how often, when it repeats; NULL fires once"},
			{Name: "fires_at", Type: Time, Note: "the next time it fires"},
			{Name: "action", Type: Text, Note: "what it does"},
			{Name: "agent", Type: Text, Nullable: true, Note: "the agent it is for"},
			{Name: "last_fired_at", Type: Time, Nullable: true, Note: "NULL until it first fires"},
		},
	})
	Register(Table{
		Name: "agent_state", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "one agent as it is now, on the machine that hosts it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "machine", Type: Text, Note: "the machine hosting it"},
			{Name: "state", Type: Text, Check: "state IN ('running', 'parked', 'stopped')"},
			{Name: "session_id", Type: Text, Nullable: true, Note: "its current session"},
			{Name: "launcher", Type: Text, Note: "open: tmux, superset and others"},
			{Name: "since", Type: Time, Note: "when it came to this state"},
			{Name: "seen_at", Type: Time, Note: "the last time it was seen alive"},
			{Name: "wake_at", Type: Time, Nullable: true, Note: "when to wake it"},
		},
	})
	const observe, standdown = "app/observe", "standdown"
	Register(Table{
		Name: "agent_shown", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "what a screen shows of one agent: each value written when it changes, never once a round, by the one domain it names; an _at that is NULL is a value not told yet",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "state", Type: Text, Nullable: true, Writer: observe, Note: "domain/state's word: working, waiting on you, idle and others; no CHECK, since DuckDB widens none in place"},
			{Name: "state_why", Type: Text, Nullable: true, Writer: observe, Note: "why it is so, or was not read"},
			{Name: "state_note", Type: Text, Nullable: true, Writer: observe, Note: "what the runtime adds: what a waiting agent waits on"},
			{Name: "state_asks", Type: Text, Nullable: true, Writer: observe, Note: "what a permission prompt asks for"},
			{Name: "state_source", Type: Text, Nullable: true, Writer: observe, Note: "the runtime's reader that said it"},
			{Name: "state_since", Type: Time, Nullable: true, Writer: observe, Note: "when it came to this state"},
			{Name: "state_at", Type: Time, Nullable: true, Writer: observe, Note: "when the state was written"},
			{Name: "context_used", Type: Integer, Nullable: true, Check: "context_used >= 0", Writer: observe, Note: "tokens; NULL for unread"},
			{Name: "context_limit", Type: Integer, Nullable: true, Check: "context_limit > 0", Writer: observe, Note: "tokens; NULL for no limit"},
			{Name: "context_why", Type: Text, Nullable: true, Writer: observe, Note: "why it was not read"},
			{Name: "context_at", Type: Time, Nullable: true, Writer: observe, Note: "when the context was written"},
			{Name: "dirty", Type: Integer, Nullable: true, Check: "dirty >= 0", Writer: standdown, Note: "changed files in its folder; NULL for unread"},
			{Name: "unpushed", Type: Integer, Nullable: true, Check: "unpushed >= 0", Writer: standdown, Note: "commits no remote holds; NULL for unread"},
			{Name: "work_why", Type: Text, Nullable: true, Writer: standdown, Note: "why it was not read"},
			{Name: "work_at", Type: Time, Nullable: true, Writer: standdown, Note: "when the unsaved work was written"},
			{Name: "need", Type: Text, Nullable: true, Writer: observe, Note: "what it needs of a person, in domain/state's words; NULL for nothing"},
			{Name: "need_why", Type: Text, Nullable: true, Writer: observe, Note: "the reason"},
			{Name: "need_at", Type: Time, Nullable: true, Writer: observe, Note: "when the need was written"},
			{Name: "pane", Type: Text, Nullable: true, Writer: observe, Note: "held or gone, as its launcher said it; NULL for unread. No CHECK here or below: DuckDB adds a column with none"},
			{Name: "pane_exit", Type: Integer, Nullable: true, Writer: observe, Note: "how its process exited; NULL where that was not read"},
			{Name: "pane_why", Type: Text, Nullable: true, Writer: observe, Note: "why it was not read"},
			{Name: "pane_started", Type: Time, Nullable: true, Writer: observe, Note: "when the run it was read in began"},
			{Name: "pane_at", Type: Time, Nullable: true, Writer: observe, Note: "when the pane was written"},
		},
	})
	Register(Table{
		Name: "sends", Kind: Live, Machine: true, PrimaryKey: []string{"project", "agent", "receiver", "sent_at"},
		Note: "one message an agent sent, kept while it counts against the rate limit",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text, Note: "who sent it"},
			{Name: "receiver", Type: Text, Note: "who it was sent to, as the sender named it"},
			{Name: "sent_at", Type: Time},
		},
	})
	Register(Table{
		Name: "ci_waits", Kind: Live, PrimaryKey: []string{"project", "agent", "repo", "run", "ref"},
		Note: "one agent's ask to be told once when a CI run ends",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text, Note: "who is told"},
			{Name: "repo", Type: Text, Note: "owner/name"},
			{Name: "run", Type: Text, Note: "the forge's id of the run; empty for a wait on a ref"},
			{Name: "ref", Type: Text, Note: "a branch or tag; empty for a wait on a run"},
			{Name: "since", Type: Time, Note: "when it was asked, or from when a run on the ref counts"},
			{Name: "until", Type: Time, Note: "when it is given up"},
			{Name: "created_at", Type: Time, Nullable: true, Note: "when the forge made the run"},
		},
	})
	Register(Table{
		Name: "probe_runs", Kind: Live, PrimaryKey: []string{"project", "name"},
		Note: "one machine probe's last run and the failure episode now on, so a restart neither repeats a run nor tells a failure twice",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "name", Type: Text, Note: "the probe"},
			{Name: "last_run_at", Type: Time, Note: "when it last ran, whatever came of it"},
			{Name: "failing_since", Type: Time, Nullable: true, Note: "when the failure now on began; NULL while the last run that read passed"},
			{Name: "code", Type: Integer, Note: "the exit of the episode's latest failed run, 0 outside one"},
			{Name: "output", Type: Text, Note: "what that run wrote, redacted and capped"},
			{Name: "unread", Type: Integer, Check: "unread >= 0", Note: "runs in a row that could not be read"},
			{Name: "why", Type: Text, Note: "why the last of them could not"},
		},
	})
	Register(Table{
		Name: "app_looks", Kind: Live, PrimaryKey: []string{"project"},
		Note: "when a person last looked at the fleet in the app, so it says what happened since",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "looked_at", Type: Time, Note: "when the reading they left was made; it only moves forward"},
		},
	})
	Register(Table{
		Name: "notices", Kind: Live, PrimaryKey: []string{"project", "ask", "step", "channel", "recipient"},
		Note: "one notice: an ask told to one person or agent on one channel at one escalation step, once",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "ask", Type: Text, Note: "what it is about: one episode of one agent's finding"},
			{Name: "step", Type: Integer, Check: "step >= 0", Note: "the escalation step, from 1; 0 for a message to an agent, or the record"},
			{Name: "channel", Type: Text, Note: "inbox, push, record and others"},
			{Name: "recipient", Type: Text, Note: "the operator or an agent; record for the record"},
			{Name: "kind", Type: Text, Check: "kind IN ('info', 'ask', 'approval')"},
			{Name: "agent", Type: Text, Note: "the agent the ask is about"},
			{Name: "line", Type: Text, Note: "the line that tells of it, redacted"},
			{Name: "state", Type: Text, Check: "state IN ('held', 'sent', 'failed', 'cut', 'closed')",
				Note: "cut: to a person in an unattended phase, kept and not sent until it is attended"},
			{Name: "due_at", Type: Time, Note: "when a held or failed notice goes"},
			{Name: "sent_at", Type: Time, Nullable: true},
			{Name: "closed_at", Type: Time, Nullable: true, Note: "when its ask was answered or gone"},
			{Name: "created_at", Type: Time},
			{Name: "attempts", Type: Integer, Check: "attempts >= 0", Note: "the sends tried"},
			{Name: "last_error", Type: Text, Nullable: true, Note: "the last send's failure, redacted"},
			{Name: "tried_at", Type: Time, Nullable: true, Note: "when the last send was tried"},
			{Name: "failing_since", Type: Time, Nullable: true, Note: "the first failed send since the row last went; NULL once one goes"},
		},
	})
	Register(Table{
		Name: "host_timers", Kind: Live, PrimaryKey: []string{"project", "machine", "agent", "kind", "ref"},
		Note: "one timer of the Host on one machine, for one agent there; only the Host writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "machine", Type: Text, Note: "the machine whose Host keeps it"},
			{Name: "agent", Type: Text, Note: "the agent it acts on"},
			{Name: "kind", Type: Text, Check: "kind IN ('wake', 'park_idle', 'ttl', 'deliver_retry', 'crash_pause', 'cut_off_hold')"},
			{Name: "ref", Type: Text, Note: "tells two timers of one kind apart, a retry's message; '' when unused"},
			{Name: "fires_at", Type: Time, Note: "when it is due"},
			{Name: "set_at", Type: Time, Note: "when it was set"},
			{Name: "attempts", Type: Integer, Default: new("0"), Check: "attempts >= 0", Note: "times it has fired"},
		},
	})
	Register(Table{
		Name: "host_queue", Kind: Live, PrimaryKey: []string{"project", "machine", "agent"},
		Note: "a start the Host of one machine accepted and holds for room or a login; only the Host writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "machine", Type: Text, Note: "the machine whose Host holds it"},
			{Name: "agent", Type: Text, Note: "the agent that waits to start"},
			{Name: "waits_for", Type: Text, Check: "waits_for IN ('place', 'memory', 'login')"},
			{Name: "reason", Type: Text, Note: "why it waits, as a person reads it"},
			{Name: "since", Type: Time, Note: "when it was accepted; the oldest starts first"},
		},
	})
	Register(Table{
		Name: "machine_room", Kind: Live, PrimaryKey: []string{"machine", "resource", "holder"},
		Note: "one holder of one shared thing on a machine: memory, a job slot, a login; a job slot's rows, one a queue, one a holder and one a waiter, are engine/host/process's alone to write, and only when they change",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "resource", Type: Text, Check: "resource IN ('memory', 'job_slot', 'login')"},
			{Name: "holder", Type: Text, Note: "the agent or the job holding it"},
			{Name: "project", Type: Text, Nullable: true, Note: "the holder's fleet"},
			{Name: "amount", Type: Integer, Check: "amount >= 0", Note: "how much it holds: bytes of memory, or 1; a queue's own row, how many slots it has, and one that waits for a slot, 0"},
			{Name: "since", Type: Time, Note: "since when it holds or waits; of a queue's own row, when its slots or its unread last changed"},
			{Name: "queue", Type: Text, Nullable: true, Note: "a job slot's queue; the queue's own row has it as its holder. NULL for memory and a login. No CHECK here or below: DuckDB adds a column with none"},
			{Name: "slot", Type: Integer, Nullable: true, Note: "the slot held, from 0; NULL for one that waits and for a queue's own row"},
			{Name: "job", Type: Text, Nullable: true, Note: "the job asked for, one of a pool's where the queue is a pool's"},
			{Name: "agent", Type: Text, Nullable: true, Note: "whose job it is; NULL for a person's"},
			{Name: "kind", Type: Text, Nullable: true, Note: "the agent's kind"},
			{Name: "priority", Type: Integer, Nullable: true, Note: "the higher goes first"},
			{Name: "pid", Type: Integer, Nullable: true, Note: "its skein job; NULL for unread"},
			{Name: "command", Type: Text, Nullable: true, Note: "what it runs, secrets masked; unread where its holder can't be read"},
			{Name: "read_since", Type: Time, Nullable: true, Note: "of a queue's own row: since when the Engine that runs has read the queue without a break; NULL while it can't"},
			{Name: "unread", Type: Text, Nullable: true, Note: "of a queue's own row: why the queue can't be read; its holders are then as last read"},
		},
	})
	Register(Table{
		Name: "account_windows", Kind: Live, Machine: true, PrimaryKey: []string{"machine", "account", "limit_window"},
		Note: "one usage window of an account on a machine as the switcher last read it, and one row of the account's own; only engine/host/process writes it, and only when it changes",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "account", Type: Text, Note: "the switcher's label, never an email"},
			{Name: "limit_window", Type: Text, Note: "five_hour, seven_day, or a model's week by its name; '' for the account's own row"},
			{Name: "used_pct", Type: Real, Nullable: true, Note: "NULL where not read, never 0"},
			{Name: "resets_at", Type: Time, Nullable: true, Note: "NULL where not read"},
			{Name: "since", Type: Time, Note: "when the row last changed"},
			{Name: "read_since", Type: Time, Nullable: true, Note: "of the account's own row: since when the Engine that runs has read it without a break; NULL while it can't"},
			{Name: "unread", Type: Text, Nullable: true, Note: "of the account's own row: why it can't be read; its windows are then as last read"},
		},
	})
	Register(Table{
		Name: "engine_fleets", Kind: Live, Machine: true, PrimaryKey: []string{"name"},
		Note: "one fleet handed to the machine's Engine, which a new Engine owns again; down takes it off",
		Columns: []Column{
			{Name: "name", Type: Text, Note: "the fleet, as its roster names its project"},
			{Name: "roster", Type: Text, Check: "roster LIKE '/%' OR roster LIKE '_:%'", Note: "the roster file, a full path"},
			{Name: "env", Type: JSON, Note: "the environment its worker runs in over the Engine's own, an object of strings"},
			{Name: "handed_at", Type: Time, Note: "when it was handed over, or its environment last changed"},
		},
	})
	Register(Table{
		Name: "launches", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "the session a start last minted or resumed for one agent, which its next start resumes; only the Host writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "session_id", Type: Text, Note: "the runtime's id of the session"},
			{Name: "at", Type: Time, Note: "when the start launched it"},
		},
	})
	Register(Table{
		Name: "instances", Kind: Live, PrimaryKey: []string{"project", "name"},
		Note: "one throwaway a run started, for the team whose share it counts against; only the Host writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "name", Type: Text, Note: "the instance's name, <kind>-<4 hex>"},
			{Name: "kind", Type: Text},
			{Name: "parent", Type: Text, Note: "the agent that ran it, empty for the operator"},
			{Name: "team", Type: Text, Nullable: true, Note: "its parent's team"},
			{Name: "task", Type: Text, Nullable: true, Note: "the task it was given"},
			{Name: "at", Type: Time, Note: "when it was run"},
		},
	})
	Register(Table{
		Name: "bindings", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "which session an agent is: written by the Engine as it takes in a session's start, and by the commands that bind one; the one way to find an agent for every launcher",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "session_id", Type: Text, Note: "the runtime's id of the session"},
			{Name: "transcript", Type: Text, Nullable: true, Note: "the session's transcript, as its start named it"},
			{Name: "cwd", Type: Text, Nullable: true},
			{Name: "pid", Type: Integer, Nullable: true, Note: "the runtime's process, null where its start did not say: unread, never 0"},
			{Name: "pid_start", Type: Text, Nullable: true, Note: "when that process started, so a pid taken later is not read as it"},
			{Name: "source", Type: Text, Nullable: true, Note: "the start's: startup, resume, clear, compact or fork, or adopt and adopt-closed"},
			{Name: "config", Type: Text, Nullable: true, Note: "the hash of the effective config the session was started with"},
			{Name: "home", Type: Text, Nullable: true, Note: "the label of the config home it runs in"},
			{Name: "account", Type: Text, Nullable: true, Note: "the account the home ran on at the start"},
			{Name: "account_by", Type: Text, Nullable: true, Check: "account_by IN ('command', 'roster')", Note: "who chose the home"},
			{Name: "run_id", Type: Text, Nullable: true, Note: "the run the session belongs to"},
			{Name: "at", Type: Time, Note: "when it was bound"},
			{Name: "step", Type: Integer, Default: new("0"), Check: "step >= 0", Note: "the session's count of turns so far"},
			{Name: "in_turn", Type: Bool, Default: new("0"), Note: "whether its last turn is still open"},
		},
	})
	Register(Table{
		Name: "agent_configs", Kind: Live, PrimaryKey: []string{"project", "agent", "kind", "key"},
		Note: "each config an agent's start kept, as skein reads it back for the plan's drift, config show and the report; the runtime is handed its own files, never these; only the Engine writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "kind", Type: Text, Check: "kind IN ('effective', 'version')", Note: "the effective config, or its configuration version"},
			{Name: "key", Type: Text, Note: "the effective config's 12-hex hash, which SKEIN_CONFIG carries, or the version's 16-hex id"},
			{Name: "body", Type: JSON, Note: "the config as domain/roster encodes it or the version's record writes it"},
			{Name: "at", Type: Time, Note: "when a start last kept it"},
		},
	})
	Register(Table{
		Name: "config_starts", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "which effective config an agent was last started with; only the Engine writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "key", Type: Text, Note: "the hash of its effective config, a row of agent_configs"},
			{Name: "flags", Type: Text, Nullable: true, Note: "the names of the flags its runtime was passed, space-separated, never a value"},
			{Name: "at", Type: Time, Note: "when it was started"},
		},
	})
	Register(Table{
		Name: "holds", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "why one agent is held down: a person's stop, an idle stand-down or a park; only the Engine writes it",
		Columns: []Column{
			{Name: "project", Type: Text, Note: "the fleet"},
			{Name: "agent", Type: Text},
			{Name: "held_by", Type: Text, Note: "the command or agent that held it, or skein for a hold it made on its own"},
			{Name: "at", Type: Time, Note: "when it was held"},
			{Name: "reason", Type: Text, Nullable: true, Check: "reason IN ('asleep', 'parked')", Note: "null for a person's stop"},
			{Name: "made_for", Type: Text, Nullable: true, Note: "why skein held it: idle_timeout, or why a park made room"},
		},
	})
	Register(Table{
		Name: "engine_runs", Kind: Live, PrimaryKey: []string{"machine", "started_at"},
		Note: "one start of the Engine on a machine",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "started_at", Type: Time},
			{Name: "started_by", Type: Text, Check: "started_by IN ('service', 'hand')"},
			{Name: "last_seen_at", Type: Time, Note: "written again about once a minute while it runs"},
			{Name: "stopped_at", Type: Time, Nullable: true, Note: "null while it runs, and for good where it ended without saying"},
			{Name: "stop_reason", Type: Text, Nullable: true, Check: "stop_reason IN ('signal', 'command', 'replaced', 'failed')"},
			{Name: "rested", Type: Bool, Default: new("0"), Note: "it stopped by itself, since nothing needed it; stop_reason is 'command' then"},
		},
	})
	Register(Table{
		Name: "job_runs", Kind: Live, PrimaryKey: []string{"machine", "job", "slot", "started_at"},
		Note: "one run of skein job holding a slot: written at the take and again at the release",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "job", Type: Text},
			{Name: "slot", Type: Integer, Check: "slot >= 0"},
			{Name: "started_at", Type: Time, Note: "when the slot was taken"},
			{Name: "queued_at", Type: Time, Check: "queued_at <= started_at", Note: "when skein job asked for it"},
			{Name: "ended_at", Type: Time, Nullable: true, Check: "ended_at >= started_at", Note: "null while it runs, and for good where the holder died first"},
			{Name: "exit", Type: Integer, Nullable: true, Note: "the command's exit status, null with ended_at"},
			{Name: "project", Type: Text, Nullable: true, Note: "NULL: run outside a project"},
			{Name: "agent", Type: Text, Nullable: true, Note: "NULL: a person"},
			{Name: "kind", Type: Text, Nullable: true},
			{Name: "priority", Type: Integer},
			{Name: "command", Type: Text, Note: "masked, through redact"},
			{Name: "load_start", Type: Real, Nullable: true, Check: "load_start >= 0", Note: "the one-minute load average at the take; NULL: unread"},
			{Name: "load_end", Type: Real, Nullable: true, Check: "load_end >= 0", Note: "at the release"},
			{Name: "pressure_start", Type: Text, Nullable: true, Note: "the memory pressure word at the take; NULL: unread"},
			{Name: "pressure_end", Type: Text, Nullable: true, Note: "at the release"},
			{Name: "cpu_s", Type: Real, Nullable: true, Check: "cpu_s >= 0", Note: "the command's CPU time, user and system, in seconds, written at the release; NULL: unread"},
			{Name: "rss_peak", Type: Integer, Nullable: true, Check: "rss_peak >= 0", Note: "the largest resident set its tree held at a sample, in bytes; NULL: unread"},
			{Name: "load_max", Type: Real, Nullable: true, Check: "load_max >= 0", Note: "the largest one-minute load over the run's samples; NULL: unread"},
			{Name: "load_mean", Type: Real, Nullable: true, Check: "load_mean >= 0", Note: "the mean of them"},
			{Name: "load_suspect", Type: Bool, Default: new("0"), Note: "the run ended non-zero while its mean load was above the machine's cores"},
			{Name: "tree", Type: Text, Nullable: true, Note: "the tree of the clean worktree the run ran in, kept where the release read it unchanged; NULL: not clean, not a repo, or changed while it ran"},
			{Name: "proves", Type: Text, Nullable: true, Note: "the tier its job's proves names for the command (machine.toml's [jobs.<name>.proves]); NULL: none"},
		},
	})
	Register(Table{
		Name: "projects", Kind: Live, Machine: true, PrimaryKey: []string{"name"},
		Note: "one project the machine knows, by the name its roster gives it, and the roster's file",
		Columns: []Column{
			{Name: "name", Type: Text, Note: "the project, as its roster names it"},
			{Name: "roster", Type: Text, Check: "roster LIKE '/%' OR roster LIKE '_:%'", Note: "the roster file, a full path"},
			{Name: "registered_at", Type: Time, Note: "when it was registered"},
		},
	})
}
