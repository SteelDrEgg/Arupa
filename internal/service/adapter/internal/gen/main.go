// Command gen renders zz_generated.go for an adapter package from the shared
// template, so the gRPC and WASM adapters cannot drift apart.
//
// Usage (from a package directory): go run ../internal/gen -target grpc
package main

import (
	"bytes"
	_ "embed"
	"flag"
	"fmt"
	"go/format"
	"os"
	"text/template"
)

//go:embed zz_generated.go.tmpl
var source string

// params are the only things that differ between the adapters.
type params struct {
	Package     string // Go package name of the target
	ProtoImport string // import path of the generated protobuf package
	PB          string // import alias for the protobuf package
	Recv        string // receiver variable name of the Host implementation
	RecvType    string // receiver type, including pointer-ness
}

var targets = map[string]params{
	"grpc": {Package: "grpc", ProtoImport: "arupa/servicesdk/grpc/proto", PB: "grpcpb", Recv: "h", RecvType: "*hostServer"},
	"wasm": {Package: "wasm", ProtoImport: "arupa/servicesdk/wasm/proto", PB: "wasmpb", Recv: "h", RecvType: "hostFunctions"},
}

func main() {
	target := flag.String("target", "", "adapter to generate: grpc or wasm")
	out := flag.String("out", "zz_generated.go", "output file")
	flag.Parse()
	if err := run(*target, *out); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(target, out string) error {
	p, ok := targets[target]
	if !ok {
		return fmt.Errorf("unknown target %q (want grpc or wasm)", target)
	}
	tmpl, err := template.New("zz_generated").Parse(source)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, p); err != nil {
		return err
	}
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("formatting generated code: %w", err)
	}
	return os.WriteFile(out, formatted, 0o644)
}
