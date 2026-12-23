package roster

import "github.com/birdtable/skein/internal/kernel/spec"

// ForView is c as the view is handed it: its cap, its [profiles] with each
// size read, and its [accounts] homes.
func (c Machine) ForView() spec.MachineFileView {
	v := spec.MachineFileView{Cap: c.Cap, Profiles: make(map[string]spec.MachineProfile, len(c.Profiles))}
	for name, p := range c.Profiles {
		v.Profiles[name] = spec.MachineProfile{RAM: size(p.RAM), Reserve: size(p.Reserve), Cores: p.Cores, Headroom: p.Headroom, Swap: p.Swap}
	}
	for _, h := range c.Accounts.Homes {
		v.Homes = append(v.Homes, spec.ExtraHome{Label: h.Label, Dir: h.Dir, Account: h.Account})
	}
	return v
}
