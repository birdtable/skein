// Package answer is the database's side of the Engine's messages: it calls
// the method a message names and says what came of it. The socket that
// carries the messages is not here.
package answer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"reflect"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Message answers m from db, a fleet's open database or the machine's.
func Message(ctx context.Context, db any, m spec.DatabaseMessage) spec.DatabaseAnswer {
	method, err := methodOf(db, m)
	if err != nil {
		return refused(err)
	}
	if m.Run != "" && m.Number > 0 && !slices.Contains(spec.DatabaseReads(), m.Name) {
		ctx = spec.WithSentWrite(ctx, spec.SentWrite{Run: m.Run, Number: m.Number})
	}
	in, stream, err := arguments(ctx, method.Type(), m)
	if err != nil {
		return refused(err)
	}
	out := method.Call(in)
	var a spec.DatabaseAnswer
	if stream != nil {
		out = append([]reflect.Value{reflect.ValueOf(stream.Bytes())}, out...)
	}
	for _, v := range out {
		if v.Type() == reflect.TypeFor[error]() {
			if err, ok := reflect.TypeAssert[error](v); ok {
				a.Refused = spec.RefusalOf(err)
			}
			continue
		}
		raw, err := spec.WriteDatabaseValue(v.Interface())
		if err != nil {
			return refused(fmt.Errorf("%s: the answer can't be written: %w", m.Name, err))
		}
		a.Results = append(a.Results, raw)
	}
	return a
}

func refused(err error) spec.DatabaseAnswer {
	return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
}

// methodOf is the method m names on db. Only a name of the messages is
// called, whatever else db has.
func methodOf(db any, m spec.DatabaseMessage) (reflect.Value, error) {
	if err := spec.KnownDatabaseMessage(m.Name, m.Version); err != nil {
		return reflect.Value{}, err
	}
	var method reflect.Value
	if fleets, ok := db.(interface{ FleetList() spec.FleetList }); ok && m.Name == "FleetList" {
		method = reflect.ValueOf(fleets.FleetList().Read)
	} else if m.Name != "FleetList" {
		method = reflect.ValueOf(db).MethodByName(m.Name)
	}
	if !method.IsValid() {
		return reflect.Value{}, fmt.Errorf("this database does not answer %q", m.Name)
	}
	return method, nil
}

// arguments are m's, as method takes them, and the stream it writes to,
// where it takes one.
func arguments(ctx context.Context, method reflect.Type, m spec.DatabaseMessage) ([]reflect.Value, *bytes.Buffer, error) {
	var (
		in     []reflect.Value
		stream *bytes.Buffer
		args   = m.Args
	)
	for t := range method.Ins() {
		switch t {
		case reflect.TypeFor[context.Context]():
			in = append(in, reflect.ValueOf(ctx))
		case reflect.TypeFor[io.Writer]():
			stream = &bytes.Buffer{}
			in = append(in, reflect.ValueOf(stream))
		default:
			if len(args) == 0 {
				return nil, nil, fmt.Errorf("%s: too few arguments, %d", m.Name, len(m.Args))
			}
			v := reflect.New(t)
			if err := spec.ReadDatabaseValue(args[0], v.Interface()); err != nil {
				return nil, nil, fmt.Errorf("%s: an argument can't be read: %w", m.Name, err)
			}
			in, args = append(in, v.Elem()), args[1:]
		}
	}
	if len(args) != 0 {
		return nil, nil, fmt.Errorf("%s: too many arguments, %d", m.Name, len(m.Args))
	}
	return in, stream, nil
}
