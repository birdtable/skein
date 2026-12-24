package service

import "github.com/birdtable/skein/internal/kernel/spec"

// Ways is how h's manager works, for the commands. A system whose manager
// skein drives none of has the words of a login item, which are only read
// where one is driven.
func (h Host) Ways() spec.ServiceWays {
	if h.linux() {
		return spec.ServiceWays{
			UnitWord: "unit",
			AtLogin: func(user string) string {
				return "the Engine is a systemd user unit: it starts at your login, and at boot with nobody logged in only with lingering, which is off until you turn it on: loginctl enable-linger " + user
			},
			NoSession:   "; with no systemd user session (a container, a bare login) the Engine can't be a login service: log in to a session that runs systemd, or run it in a terminal with ",
			TellsNoName: true,
		}
	}
	own := h.Kind != spec.ManagerNone
	return spec.ServiceWays{
		UnitWord: "plist",
		AtLogin: func(string) string {
			return "the Engine is a login item: a reboot with nobody logged in leaves every fleet down until a login; " +
				"auto-login, or the Engine under a user that stays logged in, is the person's choice"
		},
		ForgetsOff: own, Probed: own,
	}
}
