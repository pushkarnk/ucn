package tester

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pushkarnk/ucn/src/util"
)

func TestRunTestsRemovesContainer(t *testing.T) {
	for _, test := range []struct {
		name     string
		exitCode string
		wantErr  bool
	}{
		{name: "passing tests", exitCode: "0"},
		{name: "failing tests", exitCode: "1", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "docker.log")
			script := `#!/bin/sh
printf '%s\n' "$*" >> "$UCN_DOCKER_LOG"
if [ "$1" = container ]; then
  exit 1
fi
if [ "$1" = exec ]; then
  exit "$UCN_TEST_RC"
fi
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("UCN_DOCKER_LOG", logPath)
			t.Setenv("UCN_TEST_RC", test.exitCode)
			testCommand := "true"
			config := util.UcnConfig{
				Name:    "app",
				Version: "0.1",
				Test:    &util.TestConfig{TestCommand: &testCommand},
			}

			err := RunTests(config)
			if (err != nil) != test.wantErr {
				t.Fatalf("RunTests() error = %v, wantErr = %v", err, test.wantErr)
			}
			data, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) != 4 {
				t.Fatalf("docker commands = %v, want 4 commands", lines)
			}
			if lines[2] != "exec -u 0 -w /app app-0.1-test true" {
				t.Fatalf("test command = %q", lines[2])
			}
			if lines[3] != "rm -f app-0.1-test" {
				t.Fatalf("last docker command = %q, want container removal", lines[3])
			}
		})
	}
}
