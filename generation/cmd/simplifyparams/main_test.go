package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransformQueryAndRejectUnexpectedEncoding(t *testing.T) {
	const params = `package example
 type ListParams struct { Limit OptInt; Name OptString; Header OptString }
 `
	const client = `package example
 func send(params ListParams) {
  q.EncodeParam(cfg, func(e uri.Encoder) error {
   if val, ok := params.Limit.Get(); ok { return e.EncodeValue(conv.IntToString(val)) }; return nil
  })
  q.EncodeParam(cfg, func(e uri.Encoder) error {
   if val, ok := params.Name.Get(); ok { return e.EncodeValue(conv.StringToString(val)) }; return nil
  })
  use(params.Header.Get())
 }
 `
	for _, broken := range []bool{false, true} {
		t.Run(map[bool]string{false: "supported", true: "unexpected encoder"}[broken], func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "oas_parameters_gen.go")
			c := filepath.Join(dir, "oas_client_gen.go")
			input := client
			if broken {
				input = strings.Replace(input, "conv.IntToString(val)", "conv.Other(val)", 1)
			}
			if err := os.WriteFile(p, []byte(params), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(c, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			err := run(dir)
			if broken {
				if err == nil {
					t.Fatal("expected error for unsupported query encoding")
				}
				got, _ := os.ReadFile(p)
				if string(got) != params {
					t.Fatal("modified files on failure")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Limit  int", "Name   string", "Header OptString"} {
				if !strings.Contains(string(got), want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}
			got, err = os.ReadFile(c)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"params.Limit != 0", `params.Name != ""`, "params.Header.Get()"} {
				if !strings.Contains(string(got), want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}
		})
	}
}
