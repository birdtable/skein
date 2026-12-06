// Package changecontrol is change control at the commit point (D9): whether the configuration an agent starts under came by a change
// someone other than its author approved.
//
// Reviewed joins a configuration version's pull request to the forge's
// reviews of it (spec.Forge's Reviews, #1946) and says, agent by agent,
// whether it was reviewed: a finding, never a refusal. The versions are handed in, each with its
// pull request and that request's author, as is the reader: nothing here
// reads a commit or names the forge's program. Which pull request a version
// came by is read where the versions are made, not here (#1983 says what
// remains to link them).
package changecontrol

import (
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Reviews reads a pull request's reviews, owner/repo#123, oldest first:
// spec.Forge's own, which a command wires, or a test's. An error is a
// pull request that could not be read, never one with no reviews (R5).
type Reviews interface {
	Reviews(ctx context.Context, pr string) ([]spec.Review, error)
}

// A Version is one agent's configuration version and the change it came
// by: the pull request that brought its commit, owner/repo#123, "" where
// the commit came by none, and that request's author, "" where it was not
// read.
type Version struct {
	Agent  string
	ID     string
	PR     string
	Author string
}

// A Status is what the check read of one version.
type Status string

// A version is reviewed when someone other than its author approved its
// pull request, unreviewed when nobody did or it came by no pull request,
// and unread when its reviews or its author could not be read: never
// reviewed for want of a reading (R9).
const (
	StatusReviewed   Status = "reviewed"
	StatusUnreviewed Status = "unreviewed"
	StatusUnread     Status = "unread"
)

// A Result is one agent's version as the check read it: its status, the
// approvers other than the author (sorted, for a reviewed one) and why, in
// words, for the others.
type Result struct {
	Agent     string   `json:"agent"`
	Version   string   `json:"version"`
	PR        string   `json:"pr,omitempty"`
	Status    Status   `json:"status"`
	Approvers []string `json:"approvers,omitempty"`
	Why       string   `json:"why,omitempty"`
}

// A Report is every version's result, in the order they were handed in.
// Off is a check with no reader, no forge configured, which reads nothing
// and has no results: off, never clean.
type Report struct {
	Off     bool     `json:"off"`
	Results []Result `json:"results"`
}

// Findings are the results whose version no one but its author approved.
func (r Report) Findings() []Result { return r.with(StatusUnreviewed) }

// Unread are the results whose reviews or author could not be read.
func (r Report) Unread() []Result { return r.with(StatusUnread) }

func (r Report) with(s Status) []Result {
	out := []Result{}
	for _, x := range r.Results {
		if x.Status == s {
			out = append(out, x)
		}
	}
	return out
}

// Reviewed checks each version through read, reading each pull request
// once however many agents' versions came by it. A nil read is the check
// off.
func Reviewed(ctx context.Context, read Reviews, versions []Version) Report {
	if read == nil {
		return Report{Off: true, Results: []Result{}}
	}
	type reading struct {
		reviews []spec.Review
		err     error
	}
	got := map[string]reading{}
	out := Report{Results: make([]Result, 0, len(versions))}
	for _, v := range versions {
		r := Result{Agent: v.Agent, Version: v.ID, PR: v.PR}
		switch {
		case v.PR == "":
			r.Status, r.Why = StatusUnreviewed, "its commit came by no pull request"
		case v.Author == "":
			r.Status, r.Why = StatusUnread, "the author of "+v.PR+" was not read"
		default:
			g, ok := got[v.PR]
			if !ok {
				g.reviews, g.err = read.Reviews(ctx, v.PR)
				got[v.PR] = g
			}
			r.Status, r.Approvers, r.Why = judge(v, g.reviews, g.err)
		}
		out.Results = append(out.Results, r)
	}
	return out
}

// judge is v's status from its pull request's reviews, or the error that
// kept them from being read.
func judge(v Version, reviews []spec.Review, err error) (Status, []string, string) {
	if err != nil {
		return StatusUnread, nil, "the reviews of " + v.PR + " could not be read: " + err.Error()
	}
	all := Approvers(reviews)
	others := slices.DeleteFunc(slices.Clone(all), func(who string) bool {
		return strings.EqualFold(who, v.Author)
	})
	switch {
	case len(others) > 0:
		return StatusReviewed, others, ""
	case len(all) > 0:
		return StatusUnreviewed, nil, v.PR + " has no approver but its author, " + v.Author
	default:
		return StatusUnreviewed, nil, v.PR + " has no approval"
	}
}

// Approvers are the people whose standing review of a pull request is an
// approval, sorted: each reviewer's last review that is not a comment, as
// the forge counts one, so an approval later dismissed or turned to changes
// requested is none. A review with no author, a deleted account, approves
// for no one.
func Approvers(reviews []spec.Review) []string {
	last := map[string]string{}
	var order []string
	for _, r := range reviews {
		state := strings.ToUpper(r.State)
		if r.Author == "" || state == "COMMENTED" || state == "PENDING" {
			continue
		}
		who := strings.ToLower(r.Author)
		if _, ok := last[who]; !ok {
			order = append(order, r.Author)
		}
		last[who] = state
	}
	out := []string{}
	for _, who := range order {
		if last[strings.ToLower(who)] == "APPROVED" {
			out = append(out, who)
		}
	}
	slices.Sort(out)
	return out
}
