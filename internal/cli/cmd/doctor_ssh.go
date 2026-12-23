package cmd

// What doctor says of the ssh launcher's host: the checks app/doctor words with their
// fixes and app/doctor/hostfacts asks through the probe handed in here, printed beside the
// other lists.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// SSHProbe asks an ssh host one read-only question and SSHNeeds names the programs it must
// have; cmd/skein wires the ssh adapter's. A nil SSHProbe asks nothing, so the host's checks are
// unread. A test puts its own in its place, so none reaches a host.
var (
	SSHProbe doctor.SSHProbe //nolint:gochecknoglobals // wired by cmd/skein
	SSHNeeds []string        //nolint:gochecknoglobals // wired by cmd/skein
)

// printHostLists prints the lists of what skein and its launchers made or reach, in order.
func printHostLists(r DoctorReport) {
	printLauncher(r.Launcher)
	printLayouts(r.Layouts)
	printOrphans(r.Orphans)
	printDirs(r.Dirs)
	printUnseen(r.Unseen)
	printFloor(r.Floor)
	printEach(con.Note, "disk: ", ui.Fold(r.Disk))
	printSSH(r.SSH)
}

// printSSH lists each host's checks, a failure with the line a person runs.
func printSSH(hosts []doctor.SSHHost) {
	for _, h := range hosts {
		good, parts := 0, []string{}
		for _, c := range h.Checks {
			switch {
			case c.Skipped:
				parts = append(parts, con.Note(c.Name+": "+c.Detail))
			case c.Unread:
				parts = append(parts, con.Bad(c.Name+": not read: "+c.Detail))
			case !c.OK:
				parts = append(parts, con.Bad(c.Name+": "+c.Detail+"; "+c.Fix))
			default:
				good++
			}
		}
		if good > 0 {
			parts = append([]string{con.Good(fmt.Sprintf("%d of %d checks pass", good, len(h.Checks)))}, parts...)
		}
		con.Log("%s %s  %s", con.Column("ssh", 14), h.Host, strings.Join(parts, " · "))
	}
}
