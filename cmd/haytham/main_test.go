package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestHashFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"scenario", "hash-flag"}, strings.NewReader("foo\n"), &out); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae" {
		t.Errorf("hash = %s", got)
	}
}

func TestValidateRepoScenarios(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"scenario", "validate", "../../scenarios/dvwa", "../../scenarios/vm-demo/scenario.yaml"}, nil, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if err := run(context.Background(), []string{"scenario", "validate", "main.go"}, nil, &out); err == nil {
		t.Error("validated a Go file")
	}
}
