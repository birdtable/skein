package machine

import (
	"os/user"
	"strconv"
	"time"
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
// name failed with it and only a reboot cleared it (#3606). This is the one
// place skein asks for the user: its commands take the user from $HOME and
// the uid, so a host in that state still stops what runs. A lookup that does
// not answer in UserLookupTimeout fails too.
func UserLookup(uid int) string {
	return userLookup(uid, lookupUser)
}

// userLookup is UserLookup through lookup, which a test makes fail.
func userLookup(uid int, lookup func(string) error) string {
	done := make(chan error, 1)
	go func() { done <- lookup(strconv.Itoa(uid)) }()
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
