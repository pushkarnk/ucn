package imager

import (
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

func TestSplitDeps(t *testing.T) {
	apt, snaps := splitDeps([]string{"cargo", "snap:dotNET", "rustc", "snap:example"})
	if !reflect.DeepEqual(apt, []string{"cargo", "rustc"}) || !reflect.DeepEqual(snaps, []string{"dotNET", "example"}) {
		t.Fatalf("apt = %v, snaps = %v", apt, snaps)
	}
}

func TestRockcraftYAMLRoundTrip(t *testing.T) {
	r := rockcraft{
		Name:        "demo",
		Base:        "bare",
		Summary:     "demo",
		Description: "line one\nline two",
		Environment: &orderedMap[string]{},
		Parts:       orderedMap[part]{},
	}
	r.Environment.set("FIRST", "1")
	r.Environment.set("SECOND", "2")
	addAppService(&r, "echo 'hello'")
	build := yamlBlockString("craftctl default\necho done")
	r.Parts.set("runtime", part{Plugin: ptr("nil")})
	r.Parts.set("app", part{After: r.Parts.keys(), OverrideBuild: &build})

	data, err := yaml.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "description: |") || !strings.Contains(text, "override-build: |") {
		t.Fatalf("multi-line values were not emitted as literal blocks:\n%s", text)
	}
	if strings.Index(text, "FIRST:") > strings.Index(text, "SECOND:") {
		t.Fatalf("environment order was not preserved:\n%s", text)
	}
	partsText := text[strings.Index(text, "parts:\n"):]
	if strings.Index(partsText, "runtime:") > strings.Index(partsText, "app:") {
		t.Fatalf("part order was not preserved:\n%s", text)
	}

	var decoded rockcraft
	if err := yaml.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Description != r.Description || decoded.Parts.entries[1].value.OverrideBuild == nil || *decoded.Parts.entries[1].value.OverrideBuild != build {
		t.Fatalf("block strings did not round-trip: %#v", decoded)
	}
	if decoded.Services == nil || len(decoded.Services.entries) != 1 {
		t.Fatalf("Pebble service did not round-trip: %#v", decoded.Services)
	}
	service := decoded.Services.entries[0].value
	if service.Startup != "disabled" || service.WorkingDir != "/app" ||
		service.UserID == nil || *service.UserID != 0 ||
		service.Command != `sh -e -c 'exec echo '"'"'hello'"'"''` {
		t.Fatalf("unexpected Pebble service: %#v", service)
	}
}

func TestAppServiceExecsFinalCommand(t *testing.T) {
	r := rockcraft{}
	addAppService(&r, "mvn package\njava -cp app Main")
	service := r.Services.entries[0].value
	want := `sh -e -c 'mvn package
exec java -cp app Main'`
	if service.Command != want {
		t.Fatalf("service command = %q, want %q", service.Command, want)
	}
}

func TestOrganizeScriptDaemonUser(t *testing.T) {
	script := organizeScript(rockcraft{RunUser: ptr("_daemon_")})
	if !strings.HasSuffix(script, `chown -R 584792:584792 "$CRAFT_PART_INSTALL/app-orig"`) {
		t.Fatalf("unexpected script:\n%s", script)
	}
}

func TestEnsureShell(t *testing.T) {
	r := rockcraft{}
	r.Parts.set("openjdk", part{StagePackages: []string{"base-passwd_data", "bash_bins"}})
	if shell := ensureShell(&r); shell != "" || !reflect.DeepEqual(r.Parts.keys(), []string{"openjdk"}) {
		t.Fatalf("existing shell was not reused: shell = %q, parts = %v", shell, r.Parts.keys())
	}

	r = rockcraft{}
	build := yamlBlockString("chisel cut --root $CRAFT_PART_INSTALL bash_bins")
	r.Parts.set("runtime", part{OverrideBuild: &build})
	if shell := ensureShell(&r); shell != "" || !reflect.DeepEqual(r.Parts.keys(), []string{"runtime"}) {
		t.Fatalf("Chisel-provided shell was not reused: shell = %q, parts = %v", shell, r.Parts.keys())
	}

	r = rockcraft{}
	if shell := ensureShell(&r); shell != "dash" || !reflect.DeepEqual(r.Parts.keys(), []string{"shell"}) {
		t.Fatalf("dash was not added: shell = %q, parts = %v", shell, r.Parts.keys())
	}
}

func TestClearAdoptInfo(t *testing.T) {
	r := rockcraft{AdoptInfo: ptr("set-version")}
	r.Parts.set("set-version", part{OverrideBuild: ptr(yamlBlockString("craftctl set version=1"))})
	clearAdoptInfo(&r)
	if r.AdoptInfo != nil || len(r.Parts.entries) != 1 {
		t.Fatalf("adopt-info was not cleared: %#v", r)
	}
	part := r.Parts.entries[0].value
	if part.Plugin == nil || *part.Plugin != "nil" || part.OverrideBuild != nil {
		t.Fatalf("metadata part was not disabled: %#v", part)
	}
}

func TestCreateDeployRockcraftAppendsOnlyApp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/1.0-24.04/rockcraft.yaml" {
			io.WriteString(w, `[{"name":"1.0-24.04"}]`)
			return
		}
		io.WriteString(w, `name: base
base: bare
build-base: ubuntu@24.04
version: "1"
summary: base runtime
description: base runtime
services:
  runtime:
    override: replace
    startup: enabled
    command: /usr/bin/runtime
    working-dir: /
platforms:
  amd64: null
parts:
  runtime:
    plugin: nil
    stage-packages: [base-files_base]
  manifest:
    plugin: nil
    stage-snaps: [example-snap]
run-user: _daemon_
`)
	}))
	defer server.Close()

	dir := t.TempDir()
	templateDir := filepath.Join(dir, ".ucn", "toolchains")
	if err := os.MkdirAll(templateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	template := `display-name: Deploy test
discovery:
  type: branches
  url: ` + server.URL + `
rockcraft-url: ` + server.URL + `/{{.Release}}/rockcraft.yaml
app-build-prefix: apt update && apt install -y must-not-run
`
	if err := os.WriteFile(filepath.Join(templateDir, "deploy-test.yaml"), []byte(template), 0o644); err != nil {
		t.Fatal(err)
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

	data, err := createDeployRockcraft(util.UcnConfig{
		Name:             "demo",
		Version:          "0.1",
		UbuntuVersion:    "24.04",
		Toolchain:        ptr("deploy-test"),
		ToolchainVersion: ptr("1.0"),
		Deploy: &util.DeployConfig{
			BuildDeps:    []string{"gcc", "snap:go"},
			BuildCommand: ptr("go build -o demo ."),
			StartCommand: "/app/demo",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var r rockcraft
	if err := yaml.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Name != "demo" || r.Version == nil || *r.Version != "0.1" {
		t.Fatalf("unexpected deploy identity: %s %v", r.Name, r.Version)
	}
	if got, want := r.Parts.keys(), []string{"runtime", "manifest", "app"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("parts = %v, want %v", got, want)
	}
	if got := r.Parts.entries[0].value.StagePackages; !reflect.DeepEqual(got, []string{"base-files_base"}) {
		t.Fatalf("base runtime changed: %v", got)
	}
	if got := r.Parts.entries[1].value.StageSnaps; !reflect.DeepEqual(got, []string{"example-snap"}) {
		t.Fatalf("base manifest changed: %v", got)
	}

	app := r.Parts.entries[2].value
	if len(app.StagePackages) != 0 || len(app.StageSnaps) != 0 {
		t.Fatalf("deploy app stages dependencies: %#v", app)
	}
	if !reflect.DeepEqual(app.BuildPackages, []string{"gcc"}) || !reflect.DeepEqual(app.BuildSnaps, []string{"go"}) {
		t.Fatalf("build dependencies = %v, %v", app.BuildPackages, app.BuildSnaps)
	}
	if !reflect.DeepEqual(app.After, []string{"runtime", "manifest"}) {
		t.Fatalf("app after = %v", app.After)
	}
	if app.OverrideBuild == nil {
		t.Fatal("app has no build script")
	}
	script := string(*app.OverrideBuild)
	for _, want := range []string{
		"go build -o demo .\ncraftctl default\n",
		`mkdir -p "$CRAFT_PART_INSTALL/app"`,
		`chown -R 584792:584792 "$CRAFT_PART_INSTALL/app"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("build script does not contain %q:\n%s", want, script)
		}
	}
	for _, unwanted := range []string{"app-orig", "apt install", "ln -sf dash"} {
		if strings.Contains(script, unwanted) {
			t.Errorf("build script contains %q:\n%s", unwanted, script)
		}
	}

	service := r.Services.entries[len(r.Services.entries)-1]
	if service.key != "app" || service.value.Startup != "enabled" ||
		service.value.Command != "/app/demo" || service.value.WorkingDir != "/app" ||
		service.value.UserID != nil || strings.Contains(service.value.Command, "sh -") {
		t.Fatalf("unexpected deploy service: %#v %#v", service.key, service.value)
	}
}

func TestCreateDeployRockcraftRequiresProductionConfig(t *testing.T) {
	if _, err := createDeployRockcraft(util.UcnConfig{}); err == nil || err.Error() != "deploy configuration is required" {
		t.Fatalf("missing deploy config error = %v", err)
	}
	if _, err := createDeployRockcraft(util.UcnConfig{Deploy: &util.DeployConfig{}}); err == nil || err.Error() != "deploy start-command is required" {
		t.Fatalf("missing start command error = %v", err)
	}
}

func TestPrepareImageArtifactReuse(t *testing.T) {
	dir := t.TempDir()
	rockcraftPath := filepath.Join(dir, "rockcraft.yaml")
	existing := []byte("name: app\nversion: \"0.1\"\nsummary: existing\n")
	if err := os.WriteFile(rockcraftPath, existing, 0o644); err != nil {
		t.Fatal(err)
	}
	rockPath := filepath.Join(dir, "app_0.1_amd64.rock")
	if err := os.WriteFile(rockPath, []byte("rock"), 0o644); err != nil {
		t.Fatal(err)
	}

	generated, packed := false, false
	generate := func() ([]byte, error) {
		generated = true
		return []byte("generated\n"), nil
	}
	pack := func(string) error {
		packed = true
		return nil
	}
	if err := prepareImage(dir, "app_0.1", false, generate, pack); err != nil {
		t.Fatal(err)
	}
	if generated || packed {
		t.Fatal("existing YAML and rock were not reused")
	}

	if err := os.Remove(rockPath); err != nil {
		t.Fatal(err)
	}
	if err := prepareImage(dir, "app_0.1", false, generate, pack); err != nil {
		t.Fatal(err)
	}
	if generated || !packed {
		t.Fatal("existing YAML was not reused for packing")
	}
	data, err := os.ReadFile(rockcraftPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(existing) {
		t.Fatal("existing YAML was overwritten")
	}

	packed = false
	if err := prepareImage(dir, "app_0.1", true, generate, pack); err != nil {
		t.Fatal(err)
	}
	if !generated || !packed {
		t.Fatal("clean did not regenerate and pack")
	}
	data, err = os.ReadFile(rockcraftPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "generated\n" {
		t.Fatalf("clean YAML = %q", data)
	}

	mismatched := []byte("name: app-test\nversion: \"0.1\"\n")
	if err := os.WriteFile(rockcraftPath, mismatched, 0o644); err != nil {
		t.Fatal(err)
	}
	generated, packed = false, false
	if err := prepareImage(dir, "app_0.1", false, generate, pack); err != nil {
		t.Fatal(err)
	}
	if !generated || !packed {
		t.Fatal("artifacts for a different image were reused")
	}

	adoptInfo := []byte("name: app\nversion: \"0.1\"\nadopt-info: set-version\n")
	if err := os.WriteFile(rockcraftPath, adoptInfo, 0o644); err != nil {
		t.Fatal(err)
	}
	generated, packed = false, false
	if err := prepareImage(dir, "app_0.1", false, generate, pack); err != nil {
		t.Fatal(err)
	}
	if !generated || !packed {
		t.Fatal("YAML with adopt-info was reused")
	}

	stalePart := []byte("name: app\nversion: \"0.1\"\nparts:\n  set-version:\n    override-build: craftctl set version=1\n")
	if err := os.WriteFile(rockcraftPath, stalePart, 0o644); err != nil {
		t.Fatal(err)
	}
	generated, packed = false, false
	if err := prepareImage(dir, "app_0.1", false, generate, pack); err != nil {
		t.Fatal(err)
	}
	if !generated || !packed {
		t.Fatal("YAML with a stale metadata part was reused")
	}
}
