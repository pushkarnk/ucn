package imager

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
