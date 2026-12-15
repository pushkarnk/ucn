package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pushkarnk/ucn/src/deployer"
	"github.com/pushkarnk/ucn/src/imager"
	"github.com/pushkarnk/ucn/src/runner"
	"github.com/pushkarnk/ucn/src/tester"
	"github.com/pushkarnk/ucn/src/util"
)

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	util.Logf("info", "clean", "Deleted %s", path)
	return nil
}

func cleanRockcraftInstances(target, name string) error {
	output, err := exec.Command("lxc", "list", "--project", "rockcraft", "--format", "csv", "-c", "n").CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || strings.Contains(strings.ToLower(string(output)), "not found") {
			return nil
		}
		return fmt.Errorf("listing Rockcraft instances: %s: %w", strings.TrimSpace(string(output)), err)
	}
	prefixes := []string{}
	if target == "" {
		prefixes = append(prefixes, "rockcraft-"+name+"-amd64-")
	}
	if target != "test" {
		prefixes = append(prefixes, "rockcraft-"+name+"-run-amd64-")
	}
	if target != "run" {
		prefixes = append(prefixes, "rockcraft-"+name+"-test-amd64-")
	}
	for _, instance := range strings.Fields(string(output)) {
		for _, prefix := range prefixes {
			if !strings.HasPrefix(instance, prefix) {
				continue
			}
			if err := util.RunShellCommand([]string{"lxc", "--project", "rockcraft", "delete", "-f", instance}, 0); err != nil {
				return err
			}
			util.Logf("info", "clean", "Deleted Rockcraft instance %s", instance)
			break
		}
	}
	return nil
}

func confirmClean(in io.Reader, name string) error {
	fmt.Fprintf(os.Stderr, "Type the project name %q to confirm deletion: ", name)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading clean confirmation: %w", err)
	}
	if strings.TrimSpace(answer) != name {
		return errors.New("project name did not match; clean aborted")
	}
	return nil
}

func clean(target string) error {
	if target == "" {
		util.Logf("warn", "clean", "This will delete rockcraft.yaml, all .rock files, both Docker images, and Rockcraft instances")
	} else {
		util.Logf("warn", "clean", "This will delete rockcraft.yaml, %s .rock files, the %s Docker image, and %s Rockcraft instances", target, target, target)
	}
	config, configErr := util.ParseConfig()
	if target == "" {
		if configErr != nil {
			if !errors.Is(configErr, os.ErrNotExist) {
				return configErr
			}
		} else {
			if config.Name == "" {
				return errors.New("cannot confirm clean: ucn.yaml has no project name")
			}
			if err := confirmClean(os.Stdin, config.Name); err != nil {
				return err
			}
		}
	}
	if err := removeIfExists("rockcraft.yaml"); err != nil {
		return err
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".rock") {
			continue
		}
		runRock := strings.Contains(name, "-run_")
		testRock := strings.Contains(name, "-test_")
		if (target == "run" && !runRock) || (target == "test" && !testRock) {
			continue
		}
		if err := os.Remove(name); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		util.Logf("info", "clean", "Deleted %s", name)
	}
	if configErr == nil && config.Name != "" && config.Version != "" {
		images := []string{}
		if target != "test" {
			images = append(images, config.Name+"-run")
		}
		if target != "run" {
			images = append(images, config.Name+"-test")
		}
		for _, name := range images {
			if !util.DockerImageExists(name, config.Version) {
				continue
			}
			if err := util.RunShellCommand([]string{"docker", "image", "rm", "-f", name + ":" + config.Version}, 0); err != nil {
				return err
			}
			util.Logf("info", "clean", "Deleted Docker image %s:%s", name, config.Version)
		}
	}
	name := config.Name
	if name == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		name = filepath.Base(cwd)
	}
	return cleanRockcraftInstances(target, name)
}

func runDeployCommand(args []string, config util.UcnConfig) error {
	if len(args) > 0 && args[0] == "status" {
		flags := flag.NewFlagSet("deploy status", flag.ContinueOnError)
		flags.SetOutput(os.Stderr)
		all := flags.Bool("all", false, "show all UCN applications in MicroK8s")
		flags.Usage = func() {
			fmt.Fprintf(flags.Output(), "Usage: %s deploy status [--all]\n", os.Args[0])
		}
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			flags.Usage()
			return errors.New("invalid deploy status arguments")
		}
		if *all {
			return deployer.StatusAll()
		}
		return deployer.Status(".")
	}
	if len(args) == 1 && args[0] == "stop" {
		return deployer.Stop(".")
	}

	flags := flag.NewFlagSet("deploy", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	target := flags.String("target", "", "deployment target")
	deployment := flags.String("deployment", "", "deployment mechanism")
	descriptors := flags.String("descriptors", "", "directory containing Kustomize descriptors")
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Usage: %s deploy --target=microk8s --deployment=kustomize [--descriptors=<path>]\n", os.Args[0])
		fmt.Fprintf(flags.Output(), "       %s deploy status [--all]\n", os.Args[0])
		fmt.Fprintf(flags.Output(), "       %s deploy stop\n", os.Args[0])
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return errors.New("invalid deploy arguments")
	}
	if *target != "microk8s" {
		return fmt.Errorf("unsupported deployment target %q", *target)
	}
	if *deployment != "kustomize" {
		return fmt.Errorf("unsupported deployment mechanism %q", *deployment)
	}
	return deployer.Deploy(".", config, *descriptors)
}

func run() error {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <init|build|run|test|deploy|clean> [args...]\n", os.Args[0])
		return errors.New("invalid arguments")
	}
	if os.Args[1] == "init" {
		if len(os.Args) != 4 || os.Args[2] != "--" {
			fmt.Fprintf(os.Stderr, "Usage: %s init -- <rust|go|golang|java-maven|java-gradle|dotnet|python-pip|ruby|node-npm|php>\n", os.Args[0])
			return errors.New("invalid arguments")
		}
		return imager.InitConfig(os.Args[3])
	}
	if len(os.Args) == 3 && os.Args[2] == "init" {
		return imager.InitConfig(os.Args[1])
	}
	command := os.Args[1]
	buildOnly := false
	if command == "build" {
		if len(os.Args) != 3 || (os.Args[2] != "dev" && os.Args[2] != "test" && os.Args[2] != "deploy") {
			fmt.Fprintf(os.Stderr, "Usage: %s build <dev|test|deploy>\n", os.Args[0])
			return errors.New("invalid arguments")
		}
		buildOnly = true
		command = os.Args[2]
		if command == "dev" {
			command = "run"
		}
	}
	cleanTarget := ""
	if command == "clean" {
		if len(os.Args) == 2 {
			return clean("")
		}
		if len(os.Args) != 3 || (os.Args[2] != "run" && os.Args[2] != "test") {
			fmt.Fprintf(os.Stderr, "Usage: %s clean [run|test]\n", os.Args[0])
			return errors.New("invalid arguments")
		}
		command = os.Args[2]
		cleanTarget = command
	}
	if len(os.Args) == 3 && os.Args[2] == "clean" &&
		(command == "run" || command == "test") {
		cleanTarget = command
	}
	if !buildOnly && cleanTarget == "" && len(os.Args) != 2 && command != "deploy" {
		fmt.Fprintf(os.Stderr, "Usage: %s <run|test> [clean]\n", os.Args[0])
		return errors.New("invalid arguments")
	}
	if cleanTarget != "" {
		if err := clean(cleanTarget); err != nil {
			return err
		}
	}

	if command == "deploy" && len(os.Args) > 2 && os.Args[2] == "status" {
		return runDeployCommand(os.Args[2:], util.UcnConfig{})
	}

	config, err := util.ParseConfig()
	if err != nil {
		return err
	}
	switch command {
	case "run":
		if err := imager.CreateImage(".", config, false); err != nil {
			return err
		}
		if buildOnly {
			return nil
		}
		return runner.Run(".", config)
	case "test":
		if buildOnly {
			return imager.CreateTestImage(".", config, false)
		}
		if cleanTarget == "test" || !util.DockerImageExists(config.Name+"-test", config.Version) {
			if err := imager.CreateTestImage(".", config, false); err != nil {
				return err
			}
		}
		return tester.RunTests(config)
	case "deploy":
		if buildOnly || len(os.Args) == 2 {
			return imager.CreateDeployImage(".", config, false)
		}
		return runDeployCommand(os.Args[2:], config)
	case "stop":
		return nil
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", command)
		return errors.New("invalid arguments")
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
