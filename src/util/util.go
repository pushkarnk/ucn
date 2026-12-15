package util

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"gopkg.in/yaml.v3"
)

type Command int

const (
	Setup Command = iota
	TestCmd
)

func (c Command) String() string {
	return [...]string{"setup", "test_cmd"}[c]
}

type WatchConfig struct {
	Paths  []string `yaml:"paths"`
	Ignore []string `yaml:"ignore"`
}

type EnvVar struct {
	Name  string
	Value string
}

type EnvVars struct {
	Vars []EnvVar
}

func (e *EnvVars) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("environment must be a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		var v EnvVar
		if err := node.Content[i].Decode(&v.Name); err != nil {
			return err
		}
		if err := node.Content[i+1].Decode(&v.Value); err != nil {
			return err
		}
		e.Vars = append(e.Vars, v)
	}
	return nil
}

func (e EnvVars) MarshalYAML() (any, error) {
	vars := make(map[string]string, len(e.Vars))
	for _, v := range e.Vars {
		vars[v.Name] = v.Value
	}
	return vars, nil
}

type ReadinessConfig struct {
	Probe   string  `yaml:"probe"`
	Timeout *uint64 `yaml:"timeout"`
}

type RunConfig struct {
	RuntimeDeps  []string         `yaml:"system-packages"`
	SetupCommand *string          `yaml:"setup-command,omitempty"`
	StartCommand string           `yaml:"start-command"`
	PortForward  *string          `yaml:"port-forward,omitempty"`
	Readiness    *ReadinessConfig `yaml:"readiness,omitempty"`
	Watch        *WatchConfig     `yaml:"watch,omitempty"`
}

type TestConfig struct {
	BuildDeps    []string `yaml:"system-packages,omitempty"`
	SetupCommand *string  `yaml:"setup-command,omitempty"`
	TestCommand  *string  `yaml:"test-command,omitempty"`
}

type DeployConfig struct {
	BuildDeps    []string `yaml:"system-packages,omitempty"`
	BuildCommand *string  `yaml:"build-command,omitempty"`
	StartCommand string   `yaml:"start-command"`
}

type KustomizeConfig struct {
	Port int `yaml:"port"`
}

type DeploymentConfig struct {
	Kustomize *KustomizeConfig `yaml:"kustomize,omitempty"`
}

type UcnConfig struct {
	Name             string            `yaml:"name"`
	Version          string            `yaml:"version"`
	Summary          string            `yaml:"summary"`
	UbuntuVersion    string            `yaml:"ubuntu-version"`
	Toolchain        *string           `yaml:"toolchain"`
	ToolchainVersion *string           `yaml:"toolchain-version"`
	Environment      EnvVars           `yaml:"environment"`
	Run              RunConfig         `yaml:"run"`
	Test             *TestConfig       `yaml:"test"`
	Deploy           *DeployConfig     `yaml:"deploy,omitempty"`
	Deployment       *DeploymentConfig `yaml:"deployment,omitempty"`
}

func ParseConfig() (UcnConfig, error) {
	data, err := os.ReadFile("ucn.yaml")
	if err != nil {
		return UcnConfig{}, err
	}
	return parseConfigSlice(data)
}

func parseConfigSlice(data []byte) (UcnConfig, error) {
	var config UcnConfig
	err := yaml.Unmarshal(data, &config)
	return config, err
}

func Logf(level, scope, format string, args ...any) {
	if level == "debug" {
		return
	}
	color := map[string]string{
		"debug": "\x1b[36m",
		"info":  "\x1b[32m",
		"warn":  "\x1b[33m",
		"err":   "\x1b[31m",
	}[level]
	fmt.Fprintf(os.Stderr, "%s%s\x1b[0m(%s): %s\n", color, level, scope, fmt.Sprintf(format, args...))
}

func RunShellCommandStreamed(cmd []string, expectedRC int) error {
	return runShellCommand(cmd, expectedRC, true)
}

func RunShellCommand(cmd []string, expectedRC int) error {
	return runShellCommand(cmd, expectedRC, false)
}

func runShellCommand(cmd []string, expectedRC int, streamed bool) error {
	Logf("debug", "util", "Running command: %s", strings.Join(cmd, " "))
	child := exec.Command(cmd[0], cmd[1:]...)
	child.Stdin = os.Stdin
	var stdout, stderr bytes.Buffer
	if streamed {
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
	} else {
		child.Stdout = &stdout
		child.Stderr = &stderr
	}

	err := child.Run()
	if child.ProcessState != nil && child.ProcessState.ExitCode() == expectedRC {
		return nil
	}
	if child.ProcessState != nil {
		Logf("debug", "util", "Command exited with code %d", child.ProcessState.ExitCode())
		if !streamed {
			Logf("debug", "util", "%s", stderr.String())
		}
	}
	if err != nil {
		return fmt.Errorf("command %q failed: %w", strings.Join(cmd, " "), err)
	}
	return fmt.Errorf("command %q failed", strings.Join(cmd, " "))
}

func DockerImageExists(name, tag string) bool {
	return RunShellCommand([]string{"docker", "image", "inspect", name + ":" + tag}, 0) == nil
}

func DockerContainerExists(name string) bool {
	return RunShellCommand([]string{"docker", "container", "inspect", name}, 0) == nil
}

func CheckForRock(path, rockID string) (string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to open directory %s\n", path)
		return "", nil
	}
	prefix := rockID + "_"
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), prefix) && strings.HasSuffix(entry.Name(), ".rock") {
			return entry.Name(), nil
		}
	}
	return "", nil
}

func DockerRun(containerName, name, version string, config UcnConfig) error {
	if DockerContainerExists(containerName) {
		Logf("info", "util", "Replacing existing container %s", containerName)
		if err := RunShellCommand([]string{"docker", "rm", "-f", containerName}, 0); err != nil {
			return err
		}
	}

	dockerImage := name + ":" + version
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	args := []string{"docker", "run", "-d", "--init", "--user", "0", "-v", cwd + ":/app"}
	if config.Run.PortForward != nil {
		port := *config.Run.PortForward
		args = append(args, "-p", port+":"+port)
		Logf("info", "util", "Starting container %s with port forwarding for port %s", dockerImage, port)
	} else {
		Logf("info", "util", "Starting container %s without port forwarding", dockerImage)
	}
	args = append(args, "--name", containerName, "--network", "host", dockerImage)
	return RunShellCommand(args, 0)
}

func DockerRemove(name string) error {
	Logf("info", "util", "Removing container %s", name)
	return RunShellCommand([]string{"docker", "rm", "-f", name}, 0)
}

func DockerPebble(name, action string) error {
	Logf("info", "util", "Executing pebble %s for app in container: %s", action, name)
	return RunShellCommandStreamed([]string{"docker", "exec", name, "pebble", action, "app"}, 0)
}

func DockerExec(name string, config UcnConfig, cmd Command, expectedRC int) error {
	var command string
	switch cmd {
	case Setup:
		if config.Run.SetupCommand != nil {
			command = *config.Run.SetupCommand
		}
	case TestCmd:
		if config.Test != nil && config.Test.TestCommand != nil {
			command = *config.Test.TestCommand
		}
	}
	if command == "" {
		if cmd != Setup {
			Logf("err", "util", "No %s command specified in config, aborting.", cmd)
		}
		return nil
	}

	Logf("info", "util", "Executing %s command in container: %s", cmd, command)
	if cmd == TestCmd {
		args := []string{"docker", "exec", "-u", "0", "-w", "/app", name}
		args = append(args, strings.Fields(command)...)
		return RunShellCommandStreamed(args, expectedRC)
	}

	args := []string{"docker", "exec", "-u", "0", "-w", "/app", name, "sh", "-e", "-c", command}
	return RunShellCommandStreamed(args, expectedRC)
}
