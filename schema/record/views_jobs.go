package record

// init registers job_nights_v, as views.go asks of each view's file.
//
//nolint:gochecknoinits // views.go's rule
func init() {
	const takes = "job_takes"
	RegisterView(View{
		Name: "job_nights_v",
		Note: "slot takes per job, script and UTC day; a holder killed before release is not counted",
		SQL: `SELECT {ms:started_at} / 86400000 * 86400000 AS night_at, job, command, count(*) AS takes,
       sum(waited_s) AS waited_s, sum({ms:ended_at} - {ms:started_at}) / 1000 AS held_s
  FROM job_takes GROUP BY {ms:started_at} / 86400000, job, command`,
		Reads:   []string{takes},
		Returns: []string{"night_at", "job", "command", "takes", "waited_s", "held_s"},
	})
}
