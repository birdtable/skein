package machine

import "fmt"

// Watch is [watch]: what the Engine's watch tells a lead of its agents'
// use of the machine.
type Watch struct {
	// CPUOutsideJob is when a seat's processes outside a `skein job` use too
	// much CPU; unset tells nobody.
	CPUOutsideJob *CPUOutsideJob `toml:"cpu_outside_job"`
}

// CPUOutsideJob is [watch] cpu_outside_job = { cores = 3, minutes = 2 }: a
// seat whose processes outside a `skein job` use more than Cores cores for
// Minutes minutes in a row is told to its lead, once an episode.
type CPUOutsideJob struct {
	Cores   float64 `toml:"cores"`
	Minutes int     `toml:"minutes"`
}

// CPUOutside is [watch] cpu_outside_job, and whether it is set and whole.
func (c Config) CPUOutside() (cores float64, minutes int, ok bool) {
	if c.Watch == nil || c.Watch.CPUOutsideJob == nil {
		return 0, 0, false
	}
	o := c.Watch.CPUOutsideJob
	return o.Cores, o.Minutes, o.Cores > 0 && o.Minutes > 0
}

// check is what is wrong with [watch], nil for none.
func (w *Watch) check() []error {
	if w == nil || w.CPUOutsideJob == nil {
		return nil
	}
	o := w.CPUOutsideJob
	var errs []error
	if o.Cores <= 0 {
		errs = append(errs, fmt.Errorf("watch.cpu_outside_job.cores is %g, and it must be above 0", o.Cores))
	}
	if o.Minutes < 1 {
		errs = append(errs, fmt.Errorf("watch.cpu_outside_job.minutes is %d, and it must be at least 1", o.Minutes))
	}
	return errs
}
