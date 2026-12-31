package databaseclient_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// names are every message there is that skein-database answers with what it
// did: it stops and is replaced by no message yet.
func names() []string {
	return slices.DeleteFunc(slices.Concat(spec.DatabaseReads(), spec.DatabaseWrites(), spec.DatabaseUpkeep()),
		func(name string) bool { return name == "Stop" || name == "Upgrade" })
}

// Every message has its method, which sends each argument whole and hands
// each result back whole.
//
// What it costs when this fails: a read the Engine can't ask, or a field
// that is written, sent and quietly gone on the other side.
func TestEveryMessageCarriesItsArgumentsAndResultsWhole(t *testing.T) {
	t.Parallel()
	for _, name := range names() {
		var sent spec.DatabaseMessage
		var answer spec.DatabaseAnswer
		c := databaseclient.New(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			sent = m
			return answer, nil
		}, "run-1")
		method := reflect.ValueOf(c).MethodByName(name)
		if !method.IsValid() {
			t.Errorf("the client has no method for the message %s", name)
			continue
		}
		var in, args, results []reflect.Value
		var stream *bytes.Buffer
		mt := method.Type()
		for at := range mt.Ins() {
			switch at {
			case reflect.TypeFor[context.Context]():
				in = append(in, reflect.ValueOf(t.Context()))
			case reflect.TypeFor[io.Writer]():
				stream = &bytes.Buffer{}
				in = append(in, reflect.ValueOf(stream))
				results = append(results, filled(t, name, reflect.TypeFor[[]byte]()))
			default:
				v := filled(t, name, at)
				in, args = append(in, v), append(args, v)
			}
		}
		for ot := range mt.Outs() {
			if ot != reflect.TypeFor[error]() {
				results = append(results, filled(t, name, ot))
			}
		}
		for _, v := range results {
			raw, err := spec.WriteDatabaseValue(v.Interface())
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			answer.Results = append(answer.Results, raw)
		}
		out := method.Call(in)
		if err, ok := reflect.TypeAssert[error](out[len(out)-1]); ok {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if sent.Name != name || sent.Run != "run-1" || sent.Number != 1 || sent.Version != spec.DatabaseMessagesVersion {
			t.Errorf("%s sent as %+v", name, sent)
		}
		if len(sent.Args) != len(args) {
			t.Errorf("%s sent %d arguments, takes %d", name, len(sent.Args), len(args))
			continue
		}
		for i, want := range args {
			got := reflect.New(want.Type())
			if err := spec.ReadDatabaseValue(sent.Args[i], got.Interface()); err != nil || !reflect.DeepEqual(got.Elem().Interface(), want.Interface()) {
				t.Errorf("%s: argument %d arrives as %+v, sent %+v (%v)", name, i, got.Elem(), want, err)
			}
		}
		if stream != nil {
			if !bytes.Equal(stream.Bytes(), results[0].Bytes()) {
				t.Errorf("%s wrote %q", name, stream.Bytes())
			}
			continue
		}
		for i, want := range results {
			if !reflect.DeepEqual(out[i].Interface(), want.Interface()) {
				t.Errorf("%s: result %d is %+v, answered %+v", name, i, out[i], want)
			}
		}
	}
}

// filled is a value of type at with everything in it set, so a field that
// does not travel shows.
func filled(t *testing.T, name string, at reflect.Type) reflect.Value {
	t.Helper()
	v := reflect.New(at).Elem()
	fill(t, name, v, 0)
	return v
}

func fill(t *testing.T, name string, v reflect.Value, depth int) {
	t.Helper()
	if depth > 6 {
		return
	}
	switch {
	case v.Type() == reflect.TypeFor[transcriptfact.FileID]():
		id := transcriptfact.Named(transcriptfact.SourceRunLog, "x", 3, []byte("abc"))
		id.Machine = "box"
		v.Set(reflect.ValueOf(id))
		return
	case v.Type() == reflect.TypeFor[time.Time]():
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)))
		return
	case v.Type() == reflect.TypeFor[json.RawMessage]():
		v.SetBytes([]byte(`{"a":1}`))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(3)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(3)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(t, name, v.Elem(), depth+1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(t, name, v.Index(0), depth+1)
	case reflect.Array:
		for i := range v.Len() {
			fill(t, name, v.Index(i), depth+1)
		}
	case reflect.Map:
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(t, name, key, depth+1)
		fill(t, name, val, depth+1)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, val)
	case reflect.Interface:
		v.Set(reflect.ValueOf("x"))
	case reflect.Struct:
		for i := range v.NumField() {
			if !v.Type().Field(i).IsExported() {
				t.Errorf("%s: %s has a field that can't travel, %s", name, v.Type(), v.Type().Field(i).Name)
				continue
			}
			fill(t, name, v.Field(i), depth+1)
		}
	default:
		t.Errorf("%s: %s can't travel", name, v.Type())
	}
}

// A refusal keeps the error it is on the asker's side, and a database not
// reached is not one.
//
// What it costs when this fails: the Engine takes "no binding" for a fault,
// or a refused message for one to send again.
func TestARefusalIsToldFromADatabaseNotReached(t *testing.T) {
	t.Parallel()
	down := errors.New("no socket")
	var err error
	c := databaseclient.New(func(context.Context, spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return spec.DatabaseAnswer{Refused: spec.RefusalOf(spec.ErrNoBinding)}, err
	}, "run-1")
	_, got := c.Binding(t.Context(), "acme", "hub")
	var refusal *spec.DatabaseRefusal
	if !errors.Is(got, spec.ErrNoBinding) || !errors.As(got, &refusal) {
		t.Errorf("a refusal reads as %v", got)
	}
	err = down
	_, got = c.Binding(t.Context(), "acme", "hub")
	if !errors.Is(got, down) || errors.As(got, &refusal) {
		t.Errorf("a database not reached reads as %v", got)
	}
}
