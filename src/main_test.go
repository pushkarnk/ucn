package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pushkarnk/ucn/src/util"
)

func setStdin(t *testing.T, input string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() {
		os.Stdin = oldStdin
		reader.Close()
	})
}

func TestCleanCommands(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		target  string
		wantErr bool
	}{
		{name: "all", args: []string{"ucn", "clean"}},
		{name: "test", args: []string{"ucn", "clean", "test"}, target: "test", wantErr: true},
		{name: "run", args: []string{"ucn", "clean", "run"}, target: "run", wantErr: true},
		{name: "run alias", args: []string{"ucn", "run", "clean"}, target: "run", wantErr: true},
		{name: "test alias", args: []string{"ucn", "test", "clean"}, target: "test", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{
				"ucn.yaml",
				"rockcraft.yaml",
				"app_0.1_amd64.rock",
				"app-run_0.1_amd64.rock",
				"app-test_0.1_amd64.rock",
				"keep.txt",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if test.target == "" {
				config := []byte("name: app\nversion: \"0.1\"\n")
				if err := os.WriteFile(filepath.Join(dir, "ucn.yaml"), config, 0o644); err != nil {
					t.Fatal(err)
				}
				setStdin(t, "app\n")
			}
			oldWD, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "lxc"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Chdir(oldWD); err != nil {
					t.Error(err)
				}
			}()
			oldArgs := os.Args
			os.Args = test.args
			defer func() { os.Args = oldArgs }()

			runErr := run()
			if test.wantErr && runErr == nil {
				t.Fatal("clean command did not proceed to run/test")
			}
			if !test.wantErr && runErr != nil {
				t.Fatal(runErr)
			}
			want := map[string]bool{
				"ucn.yaml":                true,
				"rockcraft.yaml":          false,
				"app_0.1_amd64.rock":      test.target != "",
				"app-run_0.1_amd64.rock":  test.target == "test",
				"app-test_0.1_amd64.rock": test.target == "run",
				"keep.txt":                true,
			}
			for name, expected := range want {
				_, err := os.Stat(name)
				if exists := err == nil; exists != expected {
					t.Errorf("%s exists = %v, want %v (stat error: %v)", name, exists, expected, err)
				}
			}
		})
	}
}

func TestCleanRemovesImagesAndInstances(t *testing.T) {
	tests := []struct {
		target  string
		want    string
		wantLXC string
	}{
		{
			target: "",
			want: "image inspect app-run:0.1\n" +
				"image rm -f app-run:0.1\n" +
				"image inspect app-test:0.1\n" +
				"image rm -f app-test:0.1\n",
			wantLXC: "--project rockcraft delete -f rockcraft-app-amd64-123\n" +
				"--project rockcraft delete -f rockcraft-app-run-amd64-123\n" +
				"--project rockcraft delete -f rockcraft-app-test-amd64-123\n",
		},
		{
			target:  "run",
			want:    "image inspect app-run:0.1\nimage rm -f app-run:0.1\n",
			wantLXC: "--project rockcraft delete -f rockcraft-app-run-amd64-123\n",
		},
		{
			target:  "test",
			want:    "image inspect app-test:0.1\nimage rm -f app-test:0.1\n",
			wantLXC: "--project rockcraft delete -f rockcraft-app-test-amd64-123\n",
		},
	}
	for _, test := range tests {
		t.Run(test.target, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "docker.log")
			script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$UCN_DOCKER_LOG\"\n"
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			lxcLogPath := filepath.Join(dir, "lxc.log")
			lxcScript := `#!/bin/sh
if [ "$1" = list ]; then
  printf '%s\n' rockcraft-app-amd64-123 rockcraft-app-run-amd64-123 rockcraft-app-test-amd64-123 rockcraft-other-amd64-123 base-instance-rockcraft-buildd-base
else
  printf '%s\n' "$*" >> "$UCN_LXC_LOG"
fi
`
			if err := os.WriteFile(filepath.Join(dir, "lxc"), []byte(lxcScript), 0o755); err != nil {
				t.Fatal(err)
			}
			config := []byte("name: app\nversion: \"0.1\"\n")
			if err := os.WriteFile(filepath.Join(dir, "ucn.yaml"), config, 0o644); err != nil {
				t.Fatal(err)
			}
			if test.target == "" {
				setStdin(t, "app\n")
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("UCN_DOCKER_LOG", logPath)
			t.Setenv("UCN_LXC_LOG", lxcLogPath)
			oldWD, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Chdir(oldWD); err != nil {
					t.Error(err)
				}
			}()

			if err := clean(test.target); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != test.want {
				t.Fatalf("docker commands =\n%s\nwant:\n%s", data, test.want)
			}
			data, err = os.ReadFile(lxcLogPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != test.wantLXC {
				t.Fatalf("lxc commands =\n%s\nwant:\n%s", data, test.wantLXC)
			}
		})
	}
}

func TestCleanRejectsMismatchedProjectName(t *testing.T) {
	dir := t.TempDir()
	config := []byte("name: app\nversion: \"0.1\"\n")
	if err := os.WriteFile(filepath.Join(dir, "ucn.yaml"), config, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rockcraft.yaml", "app_0.1_amd64.rock"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(oldWD); err != nil {
			t.Error(err)
		}
	}()
	setStdin(t, "other\n")

	if err := clean(""); err == nil {
		t.Fatal("clean succeeded with a mismatched project name")
	}
	for _, name := range []string{"ucn.yaml", "rockcraft.yaml", "app_0.1_amd64.rock"} {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("%s was deleted after rejected confirmation: %v", name, err)
		}
	}
}

func TestDeployPacksRock(t *testing.T) {
	dir := t.TempDir()
	config := []byte("name: app\nversion: \"0.1\"\n")
	if err := os.WriteFile(filepath.Join(dir, "ucn.yaml"), config, 0o644); err != nil {
		t.Fatal(err)
	}
	rockcraft := []byte("name: app\nversion: \"0.1\"\nsummary: existing\n")
	if err := os.WriteFile(filepath.Join(dir, "rockcraft.yaml"), rockcraft, 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "rockcraft.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$UCN_BUILD_LOG\"\n: > app_0.1_amd64.rock\n"
	if err := os.WriteFile(filepath.Join(dir, "rockcraft"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skopeo"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("UCN_BUILD_LOG", logPath)
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(oldWD); err != nil {
			t.Error(err)
		}
	}()
	oldArgs := os.Args
	os.Args = []string{"ucn", "deploy"}
	defer func() { os.Args = oldArgs }()

	if err := run(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pack\n" {
		t.Fatalf("rockcraft commands = %q, want %q", data, "pack\n")
	}
}

func TestDeployCommandRejectsInvalidOptions(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{args: nil, want: `unsupported deployment target ""`},
		{args: []string{"--target=kubernetes", "--deployment=kustomize"}, want: `unsupported deployment target "kubernetes"`},
		{args: []string{"--target=microk8s", "--deployment=helm"}, want: `unsupported deployment mechanism "helm"`},
		{args: []string{"--target=microk8s", "--deployment=kustomize", "extra"}, want: "invalid deploy arguments"},
	}
	for _, test := range tests {
		err := runDeployCommand(test.args, util.UcnConfig{})
		if err == nil || err.Error() != test.want {
			t.Errorf("runDeployCommand(%v) error = %v, want %q", test.args, err, test.want)
		}
	}
}

func TestDeployStatusAllWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "microk8s.log")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$UCN_COMMAND_LOG"
printf '%s\n' '{"items":[]}'
`
	if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("UCN_COMMAND_LOG", logPath)
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(oldWD); err != nil {
			t.Error(err)
		}
	}()
	oldArgs := os.Args
	os.Args = []string{"ucn", "deploy", "status", "--all"}
	defer func() { os.Args = oldArgs }()

	if err := run(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "kubectl get deployments,services --all-namespaces -l app.kubernetes.io/managed-by=ucn -o json\n"
	if string(data) != want {
		t.Fatalf("microk8s command = %q, want %q", data, want)
	}
}

func TestBuildCommands(t *testing.T) {
	tests := []struct {
		target string
		name   string
		rock   string
	}{
		{target: "dev", name: "app-run", rock: "app-run_0.1_amd64.rock"},
		{target: "test", name: "app-test", rock: "app-test_0.1_amd64.rock"},
		{target: "deploy", name: "app", rock: "app_0.1_amd64.rock"},
	}
	for _, test := range tests {
		t.Run(test.target, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "ucn.yaml"), []byte("name: app\nversion: \"0.1\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rockcraft := []byte("name: " + test.name + "\nversion: \"0.1\"\nsummary: existing\n")
			if err := os.WriteFile(filepath.Join(dir, "rockcraft.yaml"), rockcraft, 0o644); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\n: > \"$UCN_ROCK\"\n"
			if err := os.WriteFile(filepath.Join(dir, "rockcraft"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "skopeo"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("UCN_ROCK", test.rock)
			oldWD, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Chdir(oldWD); err != nil {
					t.Error(err)
				}
			}()
			oldArgs := os.Args
			os.Args = []string{"ucn", "build", test.target}
			defer func() { os.Args = oldArgs }()

			if err := run(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, test.rock)); err != nil {
				t.Fatal(err)
			}
		})
	}

	for _, args := range [][]string{{"ucn", "build"}, {"ucn", "build", "invalid"}, {"ucn", "build", "dev", "extra"}} {
		oldArgs := os.Args
		os.Args = args
		err := run()
		os.Args = oldArgs
		if err == nil || err.Error() != "invalid arguments" {
			t.Fatalf("run() with %v error = %v, want invalid arguments", args, err)
		}
	}
}

func TestInitRequiresToolchainSeparator(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing separator", args: []string{"ucn", "init", "go"}, want: "invalid arguments"},
		{name: "missing toolchain", args: []string{"ucn", "init", "--"}, want: "invalid arguments"},
		{name: "separator", args: []string{"ucn", "init", "--", "not-a-toolchain"}, want: `unsupported toolchain "not-a-toolchain"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			oldArgs := os.Args
			os.Args = test.args
			defer func() { os.Args = oldArgs }()
			err := run()
			if err == nil || err.Error() != test.want {
				t.Fatalf("run() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestCleanWithoutConfigUsesDirectoryName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dotnet-sample")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "lxc.log")
	script := `#!/bin/sh
if [ "$1" = list ]; then
  printf '%s\n' rockcraft-dotnet-sample-amd64-123 rockcraft-dotnet-sample-run-amd64-123 rockcraft-dotnet-sample-test-amd64-123 rockcraft-other-amd64-123
else
  printf '%s\n' "$*" >> "$UCN_LXC_LOG"
fi
`
	if err := os.WriteFile(filepath.Join(dir, "lxc"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("UCN_LXC_LOG", logPath)
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(oldWD); err != nil {
			t.Error(err)
		}
	}()

	if err := clean(""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "--project rockcraft delete -f rockcraft-dotnet-sample-amd64-123\n" +
		"--project rockcraft delete -f rockcraft-dotnet-sample-run-amd64-123\n" +
		"--project rockcraft delete -f rockcraft-dotnet-sample-test-amd64-123\n"
	if string(data) != want {
		t.Fatalf("lxc commands =\n%s\nwant:\n%s", data, want)
	}
}
