package machine

import (
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/trust"
)

// UserLookupTimeout is the longest UserLookup waits for the OS's answer.
const UserLookupTimeout = 5 * time.Second

// lookupUser is the OS's lookup of the user with id uid: on macOS it asks
// opendirectoryd.
func lookupUser(uid string) error {
	_, err := user.LookupId(uid)
	return err
}

// UserLookup is "" when the OS answers a lookup of the user with id uid,
// and otherwise its error: on macOS, opendirectoryd answering error 141, as
// it did on 30 Nov and 2 Dec, when every program that asks for the user by
// name failed with it and only a reboot cleared it. This is the one
// place skein asks for the user: its commands take the user from $HOME and
// the uid, so a host in that state still stops what runs. A lookup that does
// not answer in UserLookupTimeout fails too.
//
// A uid below 0 is a system that numbers no users (os.Getuid's -1): there
// the user asked for is this account by the id the system does keep for it,
// as go-files' trust.Account writes it, so the lookup is still one the OS
// must answer and never a lookup of nobody.
func UserLookup(uid int) string {
	id := strconv.Itoa(uid)
	if uid < 0 {
		acct, err := trust.Account()
		if err != nil {
			return err.Error()
		}
		id = strings.TrimPrefix(acct, "uid:") // trust writes a numbered user uid:<n>
	}
	return userLookup(id, lookupUser)
}

// userLookup is UserLookup of the user with id id through lookup, which a
// test makes fail.
func userLookup(id string, lookup func(string) error) string {
	done := make(chan error, 1)
	go func() { done <- lookup(id) }()
	select {
	case err := <-done:
		if err == nil {
			return ""
		}
		return err.Error()
	case <-time.After(UserLookupTimeout):
		return "it did not answer in " + UserLookupTimeout.String()
	}
}
