package edges

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// forgeEdge is the adapter a forge call is recorded under: skein.edge.forge.<op>.
const forgeEdge = "forge"

// WrapForge is f with every call made through rec, one edge event a call,
// and l, the forge adapter's row of the table of edges, which its
// wiring in cmd/skein gives, registered in Linked. Every Wrap takes the
// adapter first, then the Recorder, then what cmd/skein supplies; it is an
// error only where Register refuses l, a link that conflicts with one held. It holds nothing of its own and
// changes no argument and no result: each method returns what f's returns.
func WrapForge(f spec.Forge, rec *Recorder, l Link) (spec.Forge, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return wrappedForge{rec: rec, f: f}, nil
}

type wrappedForge struct {
	rec *Recorder
	f   spec.Forge
}

// State is the forge's, recorded as skein.edge.forge.state.
func (w wrappedForge) State(ctx context.Context, ticket string) (out string, err error) {
	err = w.rec.Call(forgeEdge, "state", ticket, func() (Sent, error) {
		out, err = w.f.State(ctx, ticket)
		return Sent{}, err
	})
	return out, err
}

// States is the forge's many-ticket read, one call, recorded as
// skein.edge.forge.states; a forge that reads one at a time is asked so.
func (w wrappedForge) States(ctx context.Context, list []string) (out map[string]string, err error) {
	err = w.rec.Call(forgeEdge, "states", strings.Join(list, " "), func() (Sent, error) {
		if m, ok := w.f.(tickets.Many); ok {
			out, err = m.States(ctx, list)
			return Sent{}, err
		}
		out = map[string]string{}
		for _, t := range list {
			s, serr := w.f.State(ctx, t)
			if serr != nil {
				err = cmp.Or(err, serr)
				continue
			}
			out[t] = s
		}
		return Sent{}, err
	})
	return out, err
}

var _ tickets.Many = wrappedForge{}

// DefaultBranch is the forge's, recorded as skein.edge.forge.default_branch.
func (w wrappedForge) DefaultBranch(ctx context.Context, repo string) (out string, err error) {
	err = w.rec.Call(forgeEdge, "default_branch", repo, func() (Sent, error) {
		out, err = w.f.DefaultBranch(ctx, repo)
		return Sent{}, err
	})
	return out, err
}

// Protection is the forge's, recorded as skein.edge.forge.protection.
func (w wrappedForge) Protection(ctx context.Context, repo, branch string) (out spec.Protection, err error) {
	err = w.rec.Call(forgeEdge, "protection", repo+"@"+branch, func() (Sent, error) {
		out, err = w.f.Protection(ctx, repo, branch)
		return Sent{}, err
	})
	return out, err
}

// Reviews is the forge's, recorded as skein.edge.forge.reviews.
func (w wrappedForge) Reviews(ctx context.Context, pr string) (out []spec.Review, err error) {
	err = w.rec.Call(forgeEdge, "reviews", pr, func() (Sent, error) {
		out, err = w.f.Reviews(ctx, pr)
		return Sent{}, err
	})
	return out, err
}

// Checks is the forge's, recorded as skein.edge.forge.checks.
func (w wrappedForge) Checks(ctx context.Context, repo, ref string) (out []spec.Check, err error) {
	err = w.rec.Call(forgeEdge, "checks", repo+"@"+ref, func() (Sent, error) {
		out, err = w.f.Checks(ctx, repo, ref)
		return Sent{}, err
	})
	return out, err
}

// Pulls is the forge's, recorded as skein.edge.forge.pulls.
func (w wrappedForge) Pulls(ctx context.Context, repo string) ([]spec.Pull, error) {
	var pulls []spec.Pull
	err := w.rec.Call(forgeEdge, "pulls", repo, func() (sent Sent, err error) {
		pulls, err = w.f.Pulls(ctx, repo)
		return sent, err
	})
	return pulls, err
}

// Runs is the forge's, recorded as skein.edge.forge.runs.
func (w wrappedForge) Runs(ctx context.Context, repo string, since time.Time) ([]spec.CIRun, error) {
	var runs []spec.CIRun
	err := w.rec.Call(forgeEdge, "runs", repo, func() (sent Sent, err error) {
		runs, err = w.f.Runs(ctx, repo, since)
		return sent, err
	})
	return runs, err
}

// Run is the forge's, recorded as skein.edge.forge.run.
func (w wrappedForge) Run(ctx context.Context, repo, id string) (spec.CIRun, error) {
	var r spec.CIRun
	err := w.rec.Call(forgeEdge, "run", repo+"/"+id, func() (sent Sent, err error) {
		r, err = w.f.Run(ctx, repo, id)
		return sent, err
	})
	return r, err
}

// RunLog is the forge's, recorded as skein.edge.forge.run_log.
func (w wrappedForge) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	var f spec.RunLogFile
	err := w.rec.Call(forgeEdge, "run_log", repo+" "+file, func() (sent Sent, err error) {
		f, err = w.f.RunLog(ctx, repo, file, commit)
		return sent, err
	})
	return f, err
}

// PutRunLog is the forge's one write, recorded as skein.edge.forge.put_run_log.
func (w wrappedForge) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	var commit string
	err := act(ctx, func(fn func() (Sent, error)) error {
		return w.rec.Call(forgeEdge, "put_run_log", p.Repo+" "+p.File, fn)
	}, func(ctx context.Context) (sent Sent, err error) {
		commit, err = w.f.PutRunLog(ctx, p)
		return sent, err
	})
	return commit, err
}

// HostedProof is the forge's, recorded as skein.edge.forge.hosted_proof. A forge that cannot read
// a tree's proof has none to give: that is an error, never a proof.
func (w wrappedForge) HostedProof(ctx context.Context, repo, tree string) (spec.HostedProof, bool, error) {
	t, can := w.f.(spec.TreeProofs)
	if !can {
		return spec.HostedProof{}, false, errors.New("the forge reads no hosted proofs")
	}
	var p spec.HostedProof
	var ok bool
	err := w.rec.Call(forgeEdge, "hosted_proof", repo+" "+tree, func() (sent Sent, err error) {
		p, ok, err = t.HostedProof(ctx, repo, tree)
		return sent, err
	})
	return p, ok, err
}

// RunList is the forge's, recorded as skein.edge.forge.run_list. A forge that lists no runs is an
// error, never a repo with none.
func (w wrappedForge) RunList(ctx context.Context, repo string, from, to time.Time) ([]spec.CIRun, error) {
	l, can := w.f.(spec.RunLists)
	if !can {
		return nil, errors.New("the forge lists no CI runs")
	}
	var runs []spec.CIRun
	err := w.rec.Call(forgeEdge, "run_list", repo, func() (sent Sent, err error) {
		runs, err = l.RunList(ctx, repo, from, to)
		return sent, err
	})
	return runs, err
}
