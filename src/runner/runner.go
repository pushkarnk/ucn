package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/pushkarnk/ucn/src/util"
)

func Run(path string, config util.UcnConfig) error {
	rock, err := util.CheckForRock(path, config.Name+"-run_"+config.Version)
	if err != nil {
		return err
	}
	if rock == "" {
		fmt.Fprintf(os.Stderr, "No .rock file found in %s, skipping container run\n", path)
		return nil
	}
	return runInContainerImpl(rock, config)
}

func relaunch(name string, config util.UcnConfig) error {
	if err := util.DockerPebble(name, "restart"); err != nil {
		return err
	}
	return waitForReady(config)
}

func runInContainerImpl(rockName string, config util.UcnConfig) (err error) {
	util.Logf("info", "runner", "Copying %s to the docker-daemon", rockName)
	parts := strings.Split(rockName, "_")
	if len(parts) < 2 {
		return fmt.Errorf("invalid rock filename %q", rockName)
	}
	name, version := parts[0], parts[1]
	if err := util.RunShellCommand([]string{
		"skopeo", "--insecure-policy", "copy",
		"oci-archive:" + rockName,
		"docker-daemon:" + name + ":" + version,
	}, 0); err != nil {
		return err
	}
	if err := util.DockerRun(name, name, version, config); err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, util.DockerRemove(name))
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := util.DockerExec(name, config, util.Setup, 0); err != nil {
		return err
	}
	if err := util.DockerPebble(name, "start"); err != nil {
		return err
	}
	if err := waitForReady(config); err != nil {
		return err
	}
	errCh := make(chan error, 2)
	go func() {
		errCh <- util.RunShellCommandStreamed([]string{"docker", "exec", name, "pebble", "logs", "-f", "-n", "all", "app"}, 0)
	}()
	go func() {
		errCh <- watch(relaunch, name, config)
	}()
	select {
	case err := <-errCh:
		return err
	case sig := <-signals:
		return fmt.Errorf("received %s", sig)
	}
}

const defaultReadinessTimeoutSeconds uint64 = 30

func probeSucceeds(command string) bool {
	return exec.Command("sh", "-c", command).Run() == nil
}

func waitForReady(config util.UcnConfig) error {
	if config.Run.Readiness == nil || config.Run.Readiness.Probe == "" {
		return nil
	}
	command := config.Run.Readiness.Probe
	timeout := defaultReadinessTimeoutSeconds
	if config.Run.Readiness.Timeout != nil {
		timeout = *config.Run.Readiness.Timeout
	}
	util.Logf("info", "runner", "Waiting up to %ds for readiness probe: %s", timeout, command)

	for elapsed := uint64(0); elapsed < timeout; elapsed++ {
		if probeSucceeds(command) {
			util.Logf("info", "runner", "Application ready after %ds", elapsed)
			return nil
		}
		time.Sleep(time.Second)
	}
	util.Logf("err", "runner", "Readiness probe did not succeed within %ds", timeout)
	return errors.New("readiness probe timeout")
}
