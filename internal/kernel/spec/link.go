package spec

// What a fleet keeps of the link between its Orchestrator and its Hosts:
// the machines that hold its agents (fleet_hosts) and each message's route
// to its receiving agent (deliveries), the Orchestrator's; and what a Host
// holds in its outbox for the Orchestrator, drained once the Orchestrator
// has it.

import (
	"context"
	"fmt"
	"time"
)

// A fleet host's role: fleet_hosts.role.
const (
	RoleOrchestrates = "orchestrates"
	RoleHosts        = "hosts"
)

// How a fleet host is reached: fleet_hosts.link.
const (
	LinkSSH     = "ssh"
	LinkTailnet = "tailnet"
	LinkServer  = "server"
)

// A FleetHost is one machine that holds a fleet's agents: one row of the
// record's fleet_hosts. Protocol is the message version it speaks, above
// 0; LastSeen the last message from it.
type FleetHost struct {
	Project      string
	Machine      string
	Role         string // RoleOrchestrates or RoleHosts
	SkeinVersion string
	Protocol     int
	Link         string // LinkSSH, LinkTailnet or LinkServer
	LastSeen     time.Time
}

// Check refuses a host the record would not keep, as ErrRefusedRow.
func (h FleetHost) Check() error {
	switch {
	case h.Project == "" || h.Machine == "" || h.SkeinVersion == "" || h.LastSeen.IsZero():
		return fmt.Errorf("%w: a fleet host names its fleet, its machine, its skein and when it was last seen: %+v", ErrRefusedRow, h)
	case h.Role != RoleOrchestrates && h.Role != RoleHosts:
		return fmt.Errorf("%w: a fleet host orchestrates or hosts, not %q", ErrRefusedRow, h.Role)
	case h.Link != LinkSSH && h.Link != LinkTailnet && h.Link != LinkServer:
		return fmt.Errorf("%w: a fleet host is reached by ssh, the tailnet or a server, not %q", ErrRefusedRow, h.Link)
	case h.Protocol <= 0:
		return fmt.Errorf("%w: a fleet host speaks a protocol above 0, not %d", ErrRefusedRow, h.Protocol)
	}
	return nil
}

// FleetHosts are a fleet's fleet_hosts rows, as its one writer keeps them.
// PutFleetHost writes h over the row of its fleet and machine; FleetHosts
// is the fleet's, by machine.
type FleetHosts interface { //nolint:iface // port: the store implements it and the Orchestrator calls it, outside this package
	PutFleetHost(ctx context.Context, h FleetHost) error
	FleetHosts(ctx context.Context, project string) ([]FleetHost, error)
}

// A delivery's state: deliveries.state.
const (
	DeliveryWaiting   = "waiting"
	DeliveryDelivered = "delivered"
	DeliveryHeld      = "held"
)

// A MessageRoute is one message for one receiving agent, until it is
// delivered: one row of the record's deliveries. "" ToMachine is not known
// yet, and the zero NextTry no time set.
type MessageRoute struct {
	Project   string
	ActionID  string
	ToAgent   string
	ToMachine string
	State     string // DeliveryWaiting, DeliveryDelivered or DeliveryHeld
	Attempts  int
	NextTry   time.Time
}

// Check refuses a delivery the record would not keep, as ErrRefusedRow.
func (d MessageRoute) Check() error {
	switch {
	case d.Project == "" || d.ActionID == "" || d.ToAgent == "":
		return fmt.Errorf("%w: a delivery names its fleet, its message and its receiver: %+v", ErrRefusedRow, d)
	case d.State != DeliveryWaiting && d.State != DeliveryDelivered && d.State != DeliveryHeld:
		return fmt.Errorf("%w: a delivery is waiting, delivered or held, not %q", ErrRefusedRow, d.State)
	case d.Attempts < 0:
		return fmt.Errorf("%w: a delivery tried %d times", ErrRefusedRow, d.Attempts)
	}
	return nil
}

// Deliveries are a fleet's deliveries rows, as its one writer keeps them.
// PutDelivery writes d over the row of its fleet, message and receiver;
// Undelivered are the fleet's not delivered yet, the first to try first and
// those with no time set before them.
type Deliveries interface { //nolint:iface // port: the store implements it and the Orchestrator calls it, outside this package
	PutDelivery(ctx context.Context, d MessageRoute) error
	Undelivered(ctx context.Context, project string) ([]MessageRoute, error)
}

// An OutboxMessage is a message the outbox holds: the message, and the
// machine its receiving agent runs on. Its Machine, Session, Delivered and
// Held are not kept there.
type OutboxMessage struct {
	HostMessage
	ToMachine string
}

// OutboxDrain is the outbox as what has it next drains it: HeldMessages is
// a fleet's messages held, the oldest first, and SentMessage removes one
// once the Orchestrator has it, nil where there is none.
type OutboxDrain interface { //nolint:iface // port: the store implements it and the link calls it, outside this package
	HeldMessages(ctx context.Context, project string) ([]OutboxMessage, error)
	SentMessage(ctx context.Context, project, id string) error
}
