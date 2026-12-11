package imager

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pushkarnk/ucn/src/util"
	"gopkg.in/yaml.v3"
)

func TestDiscoverRockcrafts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `[
			{"name":"main"},
			{"name":"1.75-24.04"},
			{"name":"1.84-25.04"},
			{"name":"rust-1.88-26.04"},
			{"name":"1.85-24.04"},
			{"name":"1.93-26.04"},
			{"name":"17-24.04"},
			{"name":"8.0-24.04"},
			{"name":"3.14-26.04"}
		]`)
	}))
	defer server.Close()

	refs, err := discoverRockcraftsFrom(server.URL, server.URL+"/raw/{{.Release}}/rockcraft.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []rockcraftRef{
		{Release: "1.75-24.04", ToolchainVersion: "1.75", UbuntuVersion: "24.04", URL: server.URL + "/raw/1.75-24.04/rockcraft.yaml"},
		{Release: "1.85-24.04", ToolchainVersion: "1.85", UbuntuVersion: "24.04", URL: server.URL + "/raw/1.85-24.04/rockcraft.yaml"},
		{Release: "1.93-26.04", ToolchainVersion: "1.93", UbuntuVersion: "26.04", URL: server.URL + "/raw/1.93-26.04/rockcraft.yaml"},
		{Release: "17-24.04", ToolchainVersion: "17", UbuntuVersion: "24.04", URL: server.URL + "/raw/17-24.04/rockcraft.yaml"},
		{Release: "8.0-24.04", ToolchainVersion: "8.0", UbuntuVersion: "24.04", URL: server.URL + "/raw/8.0-24.04/rockcraft.yaml"},
		{Release: "3.14-26.04", ToolchainVersion: "3.14", UbuntuVersion: "26.04", URL: server.URL + "/raw/3.14-26.04/rockcraft.yaml"},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("refs = %#v, want %#v", refs, want)
	}
}

func TestInitConfig(t *testing.T) {
	refs := []rockcraftRef{
		{ToolchainVersion: "1.75", UbuntuVersion: "24.04"},
		{ToolchainVersion: "1.93", UbuntuVersion: "26.04"},
		{ToolchainVersion: "1.85", UbuntuVersion: "24.04"},
	}
	dir := t.TempDir()
	var output bytes.Buffer
	if err := initConfig(strings.NewReader("\n"), &output, dir, "rust", refs); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "ucn.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config util.UcnConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatalf("generated invalid YAML: %v\n%s", err, data)
	}
	if config.Toolchain == nil || *config.Toolchain != "rust" ||
		config.ToolchainVersion == nil || *config.ToolchainVersion != "1.85" ||
		config.UbuntuVersion != "24.04" {
		t.Fatalf("unexpected toolchain selection: %#v", config)
	}
	if want := []string{"cargo-1.85", "rustc-1.85", "gcc"}; !reflect.DeepEqual(config.Run.RuntimeDeps, want) {
		t.Fatalf("system-packages = %v, want %v", config.Run.RuntimeDeps, want)
	}
	if config.Run.StartCommand != "cargo run --offline" || config.Test == nil ||
		config.Test.TestCommand == nil || *config.Test.TestCommand != "cargo test --offline" {
		t.Fatalf("missing Rust defaults: %#v", config)
	}
	if len(config.Environment.Vars) != 3 || config.Environment.Vars[0].Name != "CARGO_HOME" {
		t.Fatalf("environment did not round-trip: %#v", config.Environment.Vars)
	}

	if err := initConfig(strings.NewReader("\n"), &output, dir, "rust", refs); err == nil {
		t.Fatal("second init overwrote ucn.yaml")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, after) {
		t.Fatal("ucn.yaml changed after failed init")
	}
}

func TestAdditionalToolchainDefaults(t *testing.T) {
	tests := []struct {
		toolchain     string
		version       string
		wantDeps      []string
		wantBuildDeps []string
		wantTest      string
	}{
		{toolchain: "dotnet", version: "8.0", wantDeps: []string{"dotnet8", "aspnetcore-runtime-8.0"}, wantBuildDeps: []string{"ca-certificates"}, wantTest: "dotnet test --no-restore"},
		{toolchain: "python", version: "3.12", wantDeps: []string{"python3-pip", "python3-venv"}, wantBuildDeps: []string{"ca-certificates"}, wantTest: "python3 -m pytest -v"},
		{toolchain: "ruby", version: "3.2", wantDeps: []string{"ruby-bundler", "coreutils", "ca-certificates"}, wantBuildDeps: []string{"ruby-bundler", "ca-certificates"}, wantTest: "bundle exec rspec"},
		{toolchain: "node", version: "18", wantDeps: []string{"npm", "coreutils"}, wantBuildDeps: []string{"npm", "ca-certificates"}, wantTest: "npm test"},
		{toolchain: "go", version: "1.22", wantDeps: []string{"golang-1.22-src"}, wantBuildDeps: []string{"ca-certificates"}, wantTest: "go test ./..."},
		{toolchain: "golang", version: "1.22", wantDeps: []string{"golang-1.22-src"}, wantBuildDeps: []string{"ca-certificates"}, wantTest: "go test ./..."},
		{toolchain: "php", version: "8.3", wantDeps: []string{"composer", "php-zip", "php-intl", "php-mbstring", "php-curl", "unzip", "coreutils", "ca-certificates"}, wantBuildDeps: []string{"composer", "php-zip", "php-intl", "php-mbstring", "php-curl", "unzip", "ca-certificates"}, wantTest: "composer test"},
	}
	for _, test := range tests {
		t.Run(test.toolchain, func(t *testing.T) {
			config, err := defaultConfig(test.toolchain, t.TempDir(), rockcraftRef{
				ToolchainVersion: test.version,
				UbuntuVersion:    "24.04",
			})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(config.Run.RuntimeDeps, test.wantDeps) {
				t.Fatalf("system-packages = %v, want %v", config.Run.RuntimeDeps, test.wantDeps)
			}
			if config.Run.StartCommand == "" || config.Test == nil || config.Test.SetupCommand == nil ||
				config.Test.TestCommand == nil || *config.Test.TestCommand != test.wantTest {
				t.Fatalf("missing %s defaults: %#v", test.toolchain, config)
			}
			if !reflect.DeepEqual(config.Test.BuildDeps, test.wantBuildDeps) {
				t.Fatalf("system-packages = %v, want %v", config.Test.BuildDeps, test.wantBuildDeps)
			}
		})
	}
}

func TestCustomToolchainTemplate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `[{"name":"9.6-24.04"}]`)
	}))
	defer server.Close()

	dir := filepath.Join(t.TempDir(), "haskell-app")
	templateDir := filepath.Join(dir, ".ucn", "toolchains")
	if err := os.MkdirAll(templateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	template := `display-name: Haskell
discovery:
  type: branches
  url: ` + server.URL + `
rockcraft-url: ` + server.URL + `/{{.Release}}/rockcraft.yaml
environment:
  CABAL_DIR: /deps/cabal
run:
  system-packages:
    - ghc-{{.ToolchainVersion}}
  setup-command: cabal build
  start-command: runhaskell {{.ProjectName}}.hs
test:
  system-packages:
    - cabal-install
  setup-command: cabal update
  test-command: cabal test
`
	if err := os.WriteFile(filepath.Join(templateDir, "haskell.yaml"), []byte(template), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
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

	refs, err := discoverRockcrafts("haskell")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].URL != server.URL+"/9.6-24.04/rockcraft.yaml" {
		t.Fatalf("refs = %#v", refs)
	}
	var output bytes.Buffer
	if err := initConfig(strings.NewReader("\n"), &output, dir, "haskell", refs); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "ucn.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config util.UcnConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Summary != "Haskell application" || config.Run.StartCommand != "runhaskell haskell-app.hs" {
		t.Fatalf("unexpected custom defaults: %#v", config)
	}
	if !reflect.DeepEqual(config.Run.RuntimeDeps, []string{"ghc-9.6"}) {
		t.Fatalf("system-packages = %v", config.Run.RuntimeDeps)
	}
	if len(config.Environment.Vars) != 1 || config.Environment.Vars[0].Name != "CABAL_DIR" {
		t.Fatalf("environment = %#v", config.Environment.Vars)
	}
}

func TestJavaBuildSystemDefaults(t *testing.T) {
	tests := []struct {
		name         string
		buildFile    string
		wrapper      bool
		wantDeps     []string
		wantRunSetup string
		wantStart    string
		wantTest     string
	}{
		{
			name:         "maven",
			buildFile:    "pom.xml",
			wantDeps:     []string{"maven"},
			wantRunSetup: "mvn -B -Dmaven.repo.local=/deps package\n",
			wantStart:    "mvn -B -Dmaven.repo.local=/deps -o package -DskipTests",
			wantTest:     "mvn -B -Dmaven.repo.local=/deps -o test",
		},
		{
			name:         "gradle wrapper",
			buildFile:    "build.gradle",
			wrapper:      true,
			wantDeps:     []string{},
			wantRunSetup: "./gradlew -g /deps --no-daemon test\n",
			wantStart:    "./gradlew -g /deps --no-daemon --offline run",
			wantTest:     "./gradlew -g /deps --no-daemon --offline cleanTest test",
		},
		{
			name:         "gradle kotlin without wrapper",
			buildFile:    "build.gradle.kts",
			wantDeps:     []string{"gradle"},
			wantRunSetup: "gradle -g /deps --no-daemon test\n",
			wantStart:    "gradle -g /deps --no-daemon --offline run",
			wantTest:     "gradle -g /deps --no-daemon --offline cleanTest test",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, test.buildFile), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if test.wrapper {
				if err := os.WriteFile(filepath.Join(dir, "gradlew"), nil, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			config, err := defaultConfig("java", dir, rockcraftRef{ToolchainVersion: "21", UbuntuVersion: "24.04"})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(config.Run.RuntimeDeps, test.wantDeps) {
				t.Fatalf("system-packages = %v, want %v", config.Run.RuntimeDeps, test.wantDeps)
			}
			if config.Run.SetupCommand == nil || strings.Contains(*config.Run.SetupCommand, "apt install") {
				t.Fatalf("runtime setup contains package installation: %#v", config.Run.SetupCommand)
			}
			if *config.Run.SetupCommand != test.wantRunSetup {
				t.Fatalf("run setup = %q, want %q", *config.Run.SetupCommand, test.wantRunSetup)
			}
			if !strings.Contains(config.Run.StartCommand, test.wantStart) {
				t.Fatalf("start command = %q, want it to contain %q", config.Run.StartCommand, test.wantStart)
			}
			if config.Test == nil || config.Test.TestCommand == nil || *config.Test.TestCommand != test.wantTest {
				t.Fatalf("test command = %#v, want %q", config.Test, test.wantTest)
			}
			if config.Test.SetupCommand == nil || strings.Contains(*config.Test.SetupCommand, "skipTests") {
				t.Fatalf("test setup does not populate test dependencies: %#v", config.Test.SetupCommand)
			}
			if config.Run.Watch == nil || !reflect.DeepEqual(config.Run.Watch.Paths, []string{"src", test.buildFile}) {
				t.Fatalf("watch paths = %#v", config.Run.Watch)
			}
		})
	}
}

func TestJavaBuildSystemRequired(t *testing.T) {
	_, err := defaultConfig("java", t.TempDir(), rockcraftRef{ToolchainVersion: "21", UbuntuVersion: "24.04"})
	if err == nil || !strings.Contains(err.Error(), "cannot detect Java build system") {
		t.Fatalf("error = %v", err)
	}
}

func TestDotnetSolutionStartCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dotnet-sample")
	config, err := defaultConfig("dotnet", dir, rockcraftRef{ToolchainVersion: "8.0", UbuntuVersion: "24.04"})
	if err != nil {
		t.Fatal(err)
	}
	if config.Run.StartCommand != "dotnet run --project DotnetSample --no-restore" {
		t.Fatalf("start command = %q", config.Run.StartCommand)
	}
}
