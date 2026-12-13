package runner

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pushkarnk/ucn/src/util"
)

func TestRunInContainerRemovesContainerOnSIGTERM(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "docker.log")
	logsReady := filepath.Join(dir, "logs-ready")
	logsDone := filepath.Join(dir, "logs-done")
	containerRemoved := filepath.Join(dir, "container-removed")
	dockerScript := `#!/bin/sh
printf '%s\n' "$*" >> "$UCN_DOCKER_LOG"
if [ "$1" = container ]; then
  exit 1
fi
if [ "$1" = exec ] && [ "$4" = logs ]; then
  : > "$UCN_LOGS_READY"
  while [ ! -e "$UCN_CONTAINER_REMOVED" ]; do
    sleep 0.05
  done
  : > "$UCN_LOGS_DONE"
fi
if [ "$1" = rm ]; then
  : > "$UCN_CONTAINER_REMOVED"
  while [ ! -e "$UCN_LOGS_DONE" ]; do
    sleep 0.05
  done
fi
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skopeo"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("UCN_DOCKER_LOG", logPath)
	t.Setenv("UCN_LOGS_READY", logsReady)
	t.Setenv("UCN_LOGS_DONE", logsDone)
	t.Setenv("UCN_CONTAINER_REMOVED", containerRemoved)
	config := util.UcnConfig{
		Name:    "app",
		Version: "0.1",
		Run: util.RunConfig{Watch: &util.WatchConfig{
			Paths: []string{t.TempDir()},
		}},
	}
	done := make(chan error, 1)
	go func() {
		done <- runInContainerImpl("app-run_0.1_amd64.rock", config)
	}()

	started := false
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for !started {
		select {
		case err := <-done:
			t.Fatalf("runner exited before SIGTERM: %v", err)
		case <-ticker.C:
			_, err := os.Stat(logsReady)
			started = err == nil
		case <-timeout.C:
			t.Fatal("timed out waiting for container logs")
		}
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "terminated") {
			t.Fatalf("runner error = %v, want SIGTERM error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not exit after SIGTERM")
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "rm -f app-run\n") {
		t.Fatalf("docker commands did not end with container removal:\n%s", data)
	}
}
