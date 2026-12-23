package read

// Home, every project on the machine and what they share; Capacity, the
// plan for a machine profile.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Home is /api/v1/projects.
func (r *Reader) Home(ctx context.Context) (api.Home, error) {
	h, _, err := r.HomeAndAgents(ctx)
	return h, err
}

// HomeAndAgents is Home and, by its project's name, the agents each count of
// it was made from, so the two never disagree.
func (r *Reader) HomeAndAgents(ctx context.Context) (api.Home, map[string][]api.Agent, error) {
	agents := map[string][]api.Agent{}
	w := r.world(ctx)
	h := api.Home{Schema: api.Schema, At: w.now, Accounts: []api.Account{}, Projects: []api.ProjectSummary{},
		NeedsYou: []api.NeedsYou{}, Unread: []api.Unread{}}
	if w.projErr != nil {
		// the registry is the Engine's: with it unread the projects are
		// unread, not none, and the page still answers (R5)
		h.Unread = append(h.Unread, unread("the project registry", api.FromRegistry, w.projErr.Error()))
		h.Machine = w.machine(0, &h.Unread)
		return h, agents, nil //nolint:nilerr // the unread registry is the answer, in h
	}
	h.Accounts, h.SwitchPct = w.apiAccounts()
	h.Unread = append(h.Unread, w.accountsUnread()...)
	running := 0
	for _, rp := range w.projects {
		s := api.ProjectSummary{Name: rp.Name, Path: "/p/" + rp.Name + "/", Status: rp.Status, Accounts: []string{}}
		f := formationOf(rp)
		if f == nil {
			if rp.Err != nil {
				h.Unread = append(h.Unread, unread("project "+rp.Name, api.FromRegistry, rp.Err.Error()))
			}
			h.Projects = append(h.Projects, s)
			continue
		}
		p := w.gather(f, earlier(w.now.Add(-feedWindow), w.now.Truncate(24*time.Hour)), false)
		snap := p.summary(&s)
		running += s.Running
		agents[rp.Name] = snap.Agents[:len(p.agents)] // no subagent
		for _, u := range snap.Unread {
			if u.What == "the phase" {
				h.Unread = append(h.Unread, unread(rp.Name+"'s phase", u.Source, u.Why))
			}
		}
		h.NeedsYou = append(h.NeedsYou, snap.NeedsYou...)
		h.Projects = append(h.Projects, s)
	}
	h.NeedsYou = append(h.NeedsYou, stalledNeeds(w.stalledSlots().slots, "")...)
	sortNeeds(h.NeedsYou)
	h.Machine = w.machine(running, &h.Unread)
	return h, agents, nil
}

// summary fills s from the project now, and is the snapshot it read.
func (p *project) summary(s *api.ProjectSummary) api.Snapshot {
	w := p.w
	snap := p.snapshot(w.now)
	s.Total = len(p.f.Agents)
	var beat float64
	beats, tok, toks := 0, int64(0), false
	day := w.now.Truncate(24 * time.Hour)
	accts := map[string]bool{}
	working, unknown, queued, off, read := 0, 0, 0, 0, false
	for i, ag := range p.agents {
		a := snap.Agents[i] // the declared agents come first, in roster order
		switch g, _ := contract.GroupOf(contract.State(a.State)); g {
		case contract.GroupRunning:
			s.Running++
		case contract.GroupQueued:
			queued++
		case contract.GroupOff:
			off++
		case contract.GroupDown:
			s.Failed++
		}
		// An unknown state is not counted as not working, since unread is not
		// idle; when no
		// agent's was read, the count is unread.
		if a.State == string(contract.Unknown) {
			unknown++
		} else {
			read = true
		}
		if a.State == string(contract.Working) {
			working++
		}
		if a.Heartbeat != nil {
			beat += *a.Heartbeat
			beats++
		}
		if a.Account != nil {
			accts[*a.Account] = true
		}
		if t := p.tokens(ag, Window{From: day, To: w.now}); t.Today != nil {
			tok += t.Today.Input + t.Today.Output
			toks = true
		}
		for _, f := range ag.files {
			if s.LastActivity == nil || f.Last.After(*s.LastActivity) {
				t := f.Last
				s.LastActivity = &t
			}
		}
	}
	s.Unread, s.Queued, s.Off = new(unknown), new(queued), new(off)
	if read || len(p.agents) == 0 {
		s.Working = ptr(working)
	}
	if beats > 0 {
		s.Heartbeat = ptr(beat)
	}
	if toks {
		s.TokensToday = ptr(tok)
	}
	s.NeedsYou, s.Accounts, s.Resources, s.Phase = len(snap.NeedsYou), sorted(accts), snap.Usage, snap.Phase
	return snap
}

func (w *world) machine(running int, unreadList *[]api.Unread) api.Machine {
	m := api.Machine{Running: running, Pressure: "unread", Source: api.FromMachine}
	if w.r.cfg.Machine != nil {
		i := w.r.cfg.Machine()
		m.RAMBytes, m.Cores, m.UsedBytes, m.SwapBytes = i.RAM, i.Cores, i.Used, i.Swap
		if i.Pressure != "" {
			m.Pressure = i.Pressure
		}
		for _, u := range i.Unread {
			*unreadList = append(*unreadList, unread("the machine", api.FromMachine, u))
		}
	}
	*unreadList = append(*unreadList, unread("the machine's CPU and the rest of the machine", api.FromMachine, "the machine is not sampled"))
	var err error
	m.UnreadSlots = w.slotsUnread(unreadList)
	m.Cap, m.Config, m.ConfigFile, err = w.r.machineFile()
	if err != nil {
		*unreadList = append(*unreadList, unread("machine.toml", api.FromRegistry, err.Error()))
	}
	return m
}

// machineFile is machine.toml as read: its cap, read, none (skein takes its
// defaults, which is nothing wrong) or unread with why, and its path from ~.
func (r *Reader) machineFile() (*int, string, string, error) {
	file := r.dirs().Tilde(r.cfg.MachineFile)
	c, err := r.machineView()
	switch {
	case err == nil:
		return c.Cap, api.ConfigRead, file, nil
	case errors.Is(err, spec.ErrNoMachineFile):
		return nil, api.ConfigNone, file, nil
	default:
		return nil, api.ConfigUnread, file, err
	}
}

// machineView is machine.toml as the machine file's reader reads it, an
// error naming why where the reader was handed none.
func (r *Reader) machineView() (spec.MachineFileView, error) {
	if r.cfg.MachineView == nil {
		return spec.MachineFileView{}, errNoMachineView
	}
	return r.cfg.MachineView(r.cfg.MachineFile)
}

// errNoMachineView is a reader made with no reader of machine.toml.
var errNoMachineView = errors.New("this reader was handed no reader of machine.toml")

// Registry is /api/v1/registry: the projects' names and status, from the
// registry alone, so it answers at once where /api/v1/projects reads them all.
func (r *Reader) Registry() (api.Registry, error) {
	g := api.Registry{Schema: api.Schema, Projects: []api.Registered{}, Machine: r.layout(), Unread: []api.Unread{}}
	if r.cfg.Projects == nil {
		return g, nil
	}
	ps, err := r.cfg.Projects()
	if err != nil {
		g.Unread = append(g.Unread, unread("the project registry", api.FromRegistry, err.Error()))
		return g, nil
	}
	for _, p := range ps {
		g.Projects = append(g.Projects, api.Registered{Name: p.Name, Path: "/p/" + p.Name + "/", Status: p.Status})
	}
	return g, nil
}

// layout is the strip Home will draw, from what reads at once: machine.toml,
// the machine's own figures and cswap's accounts, never a session's record.
// The CPU card waits for the sampler, so Home serves none.
func (r *Reader) layout() api.Layout {
	l := api.Layout{Accounts: []string{}}
	l.Cap, l.Config, l.ConfigFile, _ = r.machineFile()
	if r.cfg.Machine != nil {
		l.Memory = r.cfg.Machine().Used != nil
	}
	if a, err := r.cfg.ReadAccounts(r.cfg.CswapDir); err == nil {
		for _, x := range a.Rows {
			l.Accounts = append(l.Accounts, x.Label)
		}
	}
	return l
}

func (w *world) apiAccounts() ([]api.Account, *float64) {
	out := []api.Account{}
	if w.acctsErr != nil {
		return out, nil
	}
	for _, a := range w.accts.Rows {
		x := api.Account{Name: a.Label, SessionPct: a.SessionPct, WeekPct: a.WeekPct, SessionReset: a.SessionReset,
			WeekReset: a.WeekReset, ReadAt: a.ReadAt, Active: a.Active, Source: api.FromAccounts, Scoped: []api.ScopedWindow{}}
		for _, s := range a.Scoped {
			x.Scoped = append(x.Scoped, api.ScopedWindow{Name: s.Name, Pct: s.Pct, Reset: s.Reset})
		}
		if a.ScopedWhy != "" {
			why := a.ScopedWhy
			x.ScopedUnread = &why
		}
		out = append(out, x)
	}
	return out, w.accts.SwitchPct
}

func (w *world) accountsUnread() []api.Unread {
	var out []api.Unread
	switch {
	case errors.Is(w.acctsErr, spec.ErrNoSwitcher):
		out = append(out, unread("the accounts", api.FromAccounts, reasons.NoSwitcher))
	case w.acctsErr != nil:
		out = append(out, unread("the accounts", api.FromAccounts, w.accts.Why))
	}
	for _, u := range w.accts.Unread {
		out = append(out, unread("the accounts", api.FromAccounts, u))
	}
	for _, a := range w.accts.Rows {
		if a.Why != "" {
			out = append(out, unread(a.Label+"'s usage", api.FromAccounts, a.Why))
		}
	}
	return out
}

// ErrNoProfile is a profile machine.toml does not hold.
var ErrNoProfile = errors.New("no such profile")

// Capacity is /api/v1/capacity: plan --capacity for a profile, from the
// one sample of every live agent's tree that the view takes now. It is a
// plan for a person to read and write into machine.toml,
// thin until the sampler keeps a day of samples.
func (r *Reader) Capacity(ctx context.Context, profile string) (api.Capacity, error) {
	w := r.world(ctx)
	c, err := r.machineView()
	if err != nil {
		return api.Capacity{}, fmt.Errorf("%s: %w", r.cfg.MachineFile, err)
	}
	names := make([]string, 0, len(c.Profiles))
	for n := range c.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	if profile == "" && len(names) > 0 {
		profile = names[0]
	}
	pr, ok := c.Profiles[profile]
	if !ok {
		return api.Capacity{}, Fail(ErrNoProfile, "machine.toml has no [profiles.%s], only %v", profile, names)
	}
	var here spec.MachineInfo
	if r.cfg.Machine != nil {
		here = r.cfg.Machine()
	}
	out := api.Capacity{Schema: api.Schema, Roles: []api.RoleCost{}, Fits: []api.RoleCount{}, Unread: []api.Unread{}, Binds: "unread",
		Profile: api.Profile{Name: profile, Headroom: pr.Headroom, Swap: pr.Swap}}
	switch {
	case thisMachines(pr.RAM):
		out.Profile.RAM = here.RAM
	case !pr.RAM.OK:
		return api.Capacity{}, fmt.Errorf("[profiles.%s] ram: %w", profile, notASize(pr.RAM))
	default:
		out.Profile.RAM = pr.RAM.Bytes
	}
	for _, n := range names {
		ch := api.ProfileChoice{Name: n, Title: n}
		if p := c.Profiles[n]; !thisMachines(p.RAM) {
			if p.RAM.OK {
				b := p.RAM.Bytes
				ch.RAM = &b
			}
		} else if here.RAM > 0 {
			b := here.RAM
			ch.RAM = &b
		}
		out.Profiles = append(out.Profiles, ch)
	}
	out.Profile.Cores = here.Cores
	if pr.Cores != nil {
		out.Profile.Cores = *pr.Cores
	}
	if pr.Reserve.Text != "" {
		if !pr.Reserve.OK {
			return api.Capacity{}, fmt.Errorf("[profiles.%s] reserve: %w", profile, notASize(pr.Reserve))
		}
		out.Profile.Reserve = pr.Reserve.Bytes
	} else {
		out.Unread = append(out.Unread, unread("the reserve", api.FromMachine, "the profile sets none, and the rest of the machine is not sampled"))
	}
	out.Usable = int64(float64(out.Profile.RAM-out.Profile.Reserve) * (1 - pr.Headroom))
	if w.projErr != nil {
		// No roster, no roles: the plan says why rather than fitting none.
		out.Unread = append(out.Unread, unread("the roles", api.FromRegistry, "the project registry could not be read: "+w.projErr.Error()))
	}
	roles, order := w.roleCosts()
	for _, name := range order {
		out.Roles = append(out.Roles, *roles[name])
	}
	fit(&out, roles, order)
	out.Unread = append(out.Unread, unread("each role's p95", api.FromProc, "one sample per live agent, taken now"))
	return out, nil
}

// roleCosts is each declared role's agents and the one sample of the live
// ones, across every served project, in roster order.
func (w *world) roleCosts() (map[string]*api.RoleCost, []string) {
	roles := map[string]*api.RoleCost{}
	var order []string
	samples := map[string][]float64{}
	cpus := map[string][]float64{}
	for _, rp := range w.projects {
		f := formationOf(rp)
		if f == nil {
			continue
		}
		p := w.gather(f, w.now, false)
		for _, ag := range p.agents {
			rc := roles[ag.a.Role]
			if rc == nil {
				rc = &api.RoleCost{Role: ag.a.Role, Usage: api.Usage{Source: api.FromProc}}
				roles[ag.a.Role] = rc
				order = append(order, ag.a.Role)
			}
			rc.Agents++
			if u := usageOf(p.processes(ag)); u != nil && u.MemMean != nil {
				samples[ag.a.Role] = append(samples[ag.a.Role], float64(*u.MemMean))
				cpus[ag.a.Role] = append(cpus[ag.a.Role], *u.CPUMean)
			}
		}
	}
	for role, rc := range roles {
		s := samples[role]
		rc.Usage.Samples, rc.Usage.Thin = len(s), true
		if len(s) == 0 {
			continue
		}
		mean, p95, peak := stats(s)
		rc.Usage.MemMean, rc.Usage.MemP95, rc.Usage.MemPeak = ptr(int64(mean)), ptr(int64(p95)), ptr(int64(peak))
		cm, cp, _ := stats(cpus[role])
		rc.Usage.CPUMean, rc.Usage.CPUP95 = ptr(cm), ptr(cp)
	}
	return roles, order
}

// stats are the mean, the p95 by nearest rank, and the peak.
func stats(v []float64) (mean, p95, peak float64) {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	for _, x := range s {
		mean += x
	}
	mean /= float64(len(s))
	i := int(math.Ceil(0.95*float64(len(s)))) - 1
	return mean, s[max(i, 0)], s[len(s)-1]
}

// fit is the capacity model: the roster's mix, as many times as memory and CPU
// allow, where every role has a measure. Without one the cap is null.
func fit(out *api.Capacity, roles map[string]*api.RoleCost, order []string) {
	var mem, cpu float64
	for _, name := range order {
		rc := roles[name]
		if rc.Usage.MemP95 == nil || rc.Usage.CPUMean == nil {
			out.Unread = append(out.Unread, unread(name+"'s cost", api.FromProc, "no live agent of the role to sample"))
			return
		}
		mem += float64(rc.Agents) * float64(*rc.Usage.MemP95)
		cpu += float64(rc.Agents) * *rc.Usage.CPUMean / 100
	}
	if mem <= 0 || len(order) == 0 {
		return
	}
	byMem := math.Floor(float64(out.Usable) / mem)
	times, binds := byMem, "memory"
	if cpu > 0 {
		if byCPU := math.Floor(0.7 * float64(out.Profile.Cores) / cpu); byCPU < byMem {
			times, binds = byCPU, "cpu"
		}
	}
	n := int(math.Max(times, 0))
	total := 0
	for _, name := range order {
		c := roles[name].Agents * n
		out.Fits = append(out.Fits, api.RoleCount{Role: name, Count: c})
		total += c
	}
	out.Binds, out.Cap = binds, &total
}

// thisMachines is whether a profile's ram is this machine's: unset, or
// "auto".
func thisMachines(ram spec.Size) bool { return ram.Text == "" || ram.Text == "auto" }

// notASize is a profile's size that does not read.
func notASize(s spec.Size) error { return fmt.Errorf("%q is not a size like 64G or 512M", s.Text) }
