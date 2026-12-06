package repo

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// otelFaults is each package of a go list -deps output that is under a module prefix no
// package of cmd/skein's build may carry.
func otelFaults(deps string) []string {
	otelBanned := []string{"go.opentelemetry.io", "google.golang.org/grpc", "google.golang.org/protobuf"}
	var out []string
	for p := range strings.FieldsSeq(deps) {
		if slices.ContainsFunc(otelBanned, func(b string) bool { return p == b || strings.HasPrefix(p, b+"/") }) {
			out = append(out, p)
		}
	}
	return out
}

// #2597: skein encodes the OTLP/HTTP JSON it exports itself, so no OpenTelemetry SDK or
// exporter, and none of gRPC or protobuf they bring, is linked into the binary: the SDKs and
// both exporters cost 4.7 MB (17%), and the trace exporter alone brings 66 gRPC packages. The
// OTLP proto module stays in go.mod for tests, which this does not read. The plant is a list that
// names an exporter, which has to be seen red.
//
// What it costs when this fails: the binary grows by megabytes for an SDK whose samplers and
// processors the export never uses, and carries a gRPC stack no release has audited.
func TestTheBinaryLinksNoOpenTelemetryNorGrpcNorProtobuf(t *testing.T) {
	t.Parallel()
	out, err := goCommandEnv(filepath.Join("..", "..", ".."), nil, "list", "-deps", "./cmd/skein")
	if err != nil {
		t.Fatal(err)
	}
	if got := otelFaults(string(out)); len(got) > 0 {
		t.Errorf("cmd/skein links %s: skein encodes OTLP/HTTP JSON itself (#2597)", strings.Join(got, ", "))
	}
	plant := "fmt\ngo.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp\ngoogle.golang.org/grpc/codes\nstrings\n"
	if got := otelFaults(plant); len(got) != 2 {
		t.Errorf("a list naming an exporter and grpc found %v", got)
	}
	if got := otelFaults("google.golang.org/protobufx\ngoogle.golang.org/grpcfoo\n"); len(got) != 0 {
		t.Errorf("a package that only shares a prefix's letters was refused: %v", got)
	}
}
