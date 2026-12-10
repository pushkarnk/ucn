package util

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseConfigSlice(t *testing.T) {
	data := []byte(`name: demo
version: "0.1"
summary: demo app
ubuntu-version: "24.04"
runtime-deps: [cargo]
environment:
  CARGO_HOME: /deps
run:
  setup-command: |
    apt update
    cargo fetch --locked
  start-command: cargo run
  port-forward: "8080"
  readiness:
    probe: curl -fsS http://127.0.0.1:8080/
    timeout: 120
test:
  test-command: cargo test
`)
	config, err := parseConfigSlice(data)
	if err != nil {
		t.Fatal(err)
	}
	if config.Name != "demo" {
		t.Fatalf("name = %q", config.Name)
	}
	if config.Run.SetupCommand == nil || *config.Run.SetupCommand != "apt update\ncargo fetch --locked\n" {
		t.Fatalf("unexpected setup command: %#v", config.Run.SetupCommand)
	}
	if config.Run.StartCommand != "cargo run" {
		t.Fatalf("start command = %q", config.Run.StartCommand)
	}
	if config.Run.Readiness == nil || config.Run.Readiness.Timeout == nil || *config.Run.Readiness.Timeout != 120 {
		t.Fatalf("unexpected readiness config: %#v", config.Run.Readiness)
	}
	if len(config.Environment.Vars) != 1 || config.Environment.Vars[0].Value != "/deps" {
		t.Fatalf("unexpected environment: %#v", config.Environment.Vars)
	}
	if config.Test == nil || config.Test.TestCommand == nil || *config.Test.TestCommand != "cargo test" {
		t.Fatalf("unexpected test config: %#v", config.Test)
	}
}

func TestParseSampleConfigs(t *testing.T) {
	paths, err := filepath.Glob("../../samples/*/ucn.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no sample configs found")
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		config, err := parseConfigSlice(data)
		if err != nil {
			t.Errorf("%s: %v", path, err)
		} else if config.Name == "" {
			t.Errorf("%s: empty name", path)
		}
	}
}

func TestRunShellCommandExpectedExitCode(t *testing.T) {
	if err := RunShellCommand([]string{"sh", "-c", "exit 130"}, 130); err != nil {
		t.Fatal(err)
	}
	if err := RunShellCommand([]string{"sh", "-c", "exit 1"}, 0); err == nil {
		t.Fatal("expected a non-zero exit status to fail")
	}
}
