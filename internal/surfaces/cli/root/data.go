package root

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// dataCmd is the record: its health, and the verbs over it. backup, restore
// and export are the same commands under their names of before.
func dataCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   names.Data,
		Short: "The record's health: its size, its last backup and whether it answers",
		Long: names.Expand(`Says each database the Engine holds, its size and how old its newest backup
is. It asks nothing and changes nothing. Only the Engine opens the databases,
so a person's command starts a stopped Engine and says so; an agent's says the
data is unread and exits 4.

  skein {data}
  skein {data} {backup} --to ~/backups
  skein {data} {restore}
  skein {data} {export} --to ~/exports`),
		Args: cobra.NoArgs,
		RunE: runWithDirs(func(*cobra.Command) {}, func(run *cobra.Command, d paths.Dirs) int { return cmd.Data(run.Context(), d, asJSON) }),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "Emit the machine-readable form")
	backup, planned := newBackup()
	backup.Long = strings.ReplaceAll(backup.Long, names.Tool+" "+names.Backup, names.Tool+" "+names.Data+" "+names.Backup)
	planJSON(backup, planned, "--apply")
	c.AddCommand(backup, dataRestoreCmd(), dataExportCmd())
	return c
}

func dataRestoreCmd() *cobra.Command {
	o := cmd.RestoreOptions{Asks: true}
	c := &cobra.Command{
		Use:   names.Restore,
		Short: "Put a backup in a database's place, once you type its name",
		Long: names.Expand(`Names the newest backup of the fleet's database, its age and how many ledger
lines were written after it, then asks for the backup's name. The replaced
database is kept beside the restored one, and the ledger's chain is checked.
--backup names another backup in the folder. --yes answers in advance, and for
a backup older than what is in the database only with --backup. With no
terminal and no --yes it exits 2. An agent's is refused.

  skein {data} {restore} --dry-run
  skein {data} {restore} --backup fleet-acme-20261222T030000Z.duckdb --yes`),
		Args: cobra.NoArgs,
		// it acts, so it waits for an Engine being restarted, as one with --apply does
		Annotations: map[string]string{annotationApplyUsage: ""},
		RunE: func(run *cobra.Command, a []string) error {
			cmd.Console().SetDryRun(true)
			cmd.Typed = applyLine(run, a)
			o.File = file(run)
			return withDirs(func(d paths.Dirs) int { return cmd.Restore(run.Context(), d, o) })
		},
	}
	c.Flags().StringVar(&o.From, "from", "", "The folder the backups are in (default: [backup] to in machine.toml)")
	c.Flags().StringVar(&o.Backup, "backup", "", "The backup to restore, by its file's name (default: the newest)")
	c.Flags().BoolVar(&o.Machine, "machine", false, "Restore the machine's own database, not the fleet's")
	planJSON(c, &o.JSON, "--yes")
	answers(c, &o.Yes, &o.Preview, "Restore it without asking")
	return c
}

func dataExportCmd() *cobra.Command {
	o := cmd.ExportOptions{Data: true}
	c := withApply(&cobra.Command{
		Use:   names.Export,
		Short: "Write a fleet's database to Parquet",
		Long: names.Expand(`The Engine writes every table of the fleet's database to a Parquet file of its
own, in a new folder named for the fleet and the time, with a manifest of the
rows and a sum of the files, and checks it before it answers. The folder is in
--to, or else beside the database.

  skein {data} {export} --to ~/exports
  skein {data} {export} --fleet acme --to ~/exports --apply`),
		Args: cobra.NoArgs,
		RunE: func(run *cobra.Command, _ []string) error {
			fleet, err := fleetNamed(run)
			if err != nil {
				return err
			}
			if o.Fleet = fleet; fleet == "" {
				o.File = file(run)
			}
			return withDirs(func(d paths.Dirs) int { return cmd.Export(run.Context(), d, o) })
		},
	}, "Write it (default: say what would be written)")
	c.Flags().StringVar(&o.To, "to", "", "The folder the export's own folder goes in")
	planJSON(c, &o.JSON, "--apply")
	return c
}

// planJSON gives c its plan's machine-readable form, which acts refuses.
func planJSON(c *cobra.Command, to *bool, acts string) {
	c.Flags().BoolVar(to, "json", false, "Emit the plan in its machine-readable form (not with "+acts+")")
}

// answers gives c, which asks before it acts, --yes, which answers in advance
// and is its --apply where it has one, and tells it in preview of a
// --dry-run, which asks nothing and changes nothing. The two together are
// refused.
func answers(c *cobra.Command, yes, preview *bool, yesUsage string) {
	c.Flags().BoolVarP(yes, "yes", "y", false, yesUsage)
	c.PreRunE = func(c *cobra.Command, _ []string) error {
		*preview = is(c, flagDryRun)
		switch {
		case !*yes:
			return nil
		case *preview:
			return errors.New("--dry-run changes nothing and --yes does it: give one of them")
		case c.Flags().Lookup("apply") != nil:
			return c.Flags().Set("apply", "true")
		}
		return nil
	}
}
