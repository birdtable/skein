package machine

import "github.com/birdtable/skein/internal/kernel/spec"

// ReadView is machine.toml at path as the view is handed it: its cap, its
// [profiles] with each size read, and its [accounts] homes. No file is
// ErrNoConfig, and a file that does not read is its error.
func ReadView(path string) (spec.MachineFileView, error) {
	c, err := ReadConfig(path)
	if err != nil {
		return spec.MachineFileView{}, err
	}
	return c.ForView(), nil
}

// ForView is c as the view is handed it (ReadView).
func (c Config) ForView() spec.MachineFileView {
	v := spec.MachineFileView{Cap: c.Cap, Profiles: make(map[string]spec.MachineProfile, len(c.Profiles))}
	for name, p := range c.Profiles {
		v.Profiles[name] = spec.MachineProfile{RAM: size(p.RAM), Reserve: size(p.Reserve), Cores: p.Cores, Headroom: p.Headroom, Swap: p.Swap}
	}
	for _, h := range c.Accounts.Homes {
		v.Homes = append(v.Homes, spec.ExtraHome{Label: h.Label, Dir: h.Dir, Account: h.Account})
	}
	return v
}
