package process

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// sizer measures each database by name, from its table; a name it does not
// hold is an error.
type sizer map[string]int64

func (s sizer) Size(name string) (int64, error) {
	n, ok := s[name]
	if !ok {
		return 0, errors.New("no such file")
	}
	return n, nil
}

// A measure writes one row a database, the machine's and each owned
// fleet's, a second measure that day writes over the first, and a size
// that can't be read is kept unread, never 0. An engine with no machine's
// database keeps none and says so.
//
// What it costs when this fails: doctor's growth reads a database it can't
// measure as empty, or as many rows a day as measures.
func TestEachDatabaseIsMeasuredOnceADay(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC)
	kept := &machineDB{}
	f := NewFleets(func() time.Time { return at })
	f.machine = kept
	f.dbs["acme"], f.dbs["tidy"] = nil, nil
	sizes := sizer{"machine": 100, "fleet-acme": 2048}
	if err := f.measure(t.Context(), sizes, "box", at); err != nil {
		t.Fatal(err)
	}
	sizes["fleet-acme"] = 4096
	if err := f.measure(t.Context(), sizes, "box", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	read, err := f.Sizes()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := read.DatabaseSizes(t.Context(), "box", at)
	var got []string
	for _, s := range rows {
		got = append(got, fmt.Sprintf("%s %s %s %d %s", s.Database, s.Day.Format("01-02"), s.MeasuredAt.Format("15:04"), s.Bytes, s.Unread))
	}
	want := "fleet-acme 12-08 10:30 4096 ,fleet-tidy 12-08 10:30 0 no such file,machine 12-08 10:30 100 "
	if err != nil || strings.Join(got, ",") != want {
		t.Errorf("kept %q (%v), want %q", got, err, want)
	}
	none := NewFleets(func() time.Time { return at })
	if err := none.measure(t.Context(), sizes, "box", at); err == nil {
		t.Error("no machine's database: measured, want refused")
	}
	if _, err := none.Sizes(); err == nil {
		t.Error("no machine's database: sizes read, want refused")
	}
}

// An engine whose databases can't be measured, or that has no machine's
// name, does not measure: measuring returns at once.
func TestNoSizerMeasuresNothing(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	f.machine = &machineDB{}
	f.measuring(t.Context(), Config{Machine: "box"}, time.Now)              // no Databases
	f.measuring(t.Context(), Config{Databases: sizedDatabases{}}, time.Now) // no machine's name
	if rows, _ := f.machine.(*machineDB).DatabaseSizes(t.Context(), "box", time.Time{}); len(rows) != 0 {
		t.Errorf("measured %+v, want none", rows)
	}
}

// sizedDatabases is a Databases that is a Sizer.
type sizedDatabases struct {
	Databases
	sizer
}
