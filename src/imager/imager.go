package imager

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pushkarnk/ucn/src/util"
	"gopkg.in/yaml.v3"
)

type mapEntry[T any] struct {
	key   string
	value T
}

type orderedMap[T any] struct {
	entries []mapEntry[T]
}

func (m *orderedMap[T]) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("expected a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		var entry mapEntry[T]
		if err := node.Content[i].Decode(&entry.key); err != nil {
			return err
		}
		if err := node.Content[i+1].Decode(&entry.value); err != nil {
			return err
		}
		m.entries = append(m.entries, entry)
	}
	return nil
}

func (m orderedMap[T]) MarshalYAML() (any, error) {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, entry := range m.entries {
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: entry.key}
		value := &yaml.Node{}
		if err := value.Encode(entry.value); err != nil {
			return nil, err
		}
		node.Content = append(node.Content, key, value)
	}
	return node, nil
}

func (m *orderedMap[T]) set(key string, value T) {
	for i := range m.entries {
		if m.entries[i].key == key {
			m.entries[i].value = value
			return
		}
	}
	m.entries = append(m.entries, mapEntry[T]{key: key, value: value})
}

func (m orderedMap[T]) keys() []string {
	keys := make([]string, len(m.entries))
	for i, entry := range m.entries {
		keys[i] = entry.key
	}
	return keys
}

type yamlBlockString string

func (s yamlBlockString) MarshalYAML() (any, error) {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: string(s)}
	if strings.Contains(string(s), "\n") {
		node.Style = yaml.LiteralStyle
	}
	return node, nil
}

func (s *yamlBlockString) UnmarshalYAML(node *yaml.Node) error {
	var value string
	if err := node.Decode(&value); err != nil {
		return err
	}
	*s = yamlBlockString(value)
	return nil
}

type rockcraft struct {
	Name        string                     `yaml:"name"`
	Title       *string                    `yaml:"title,omitempty"`
	Base        string                     `yaml:"base"`
	BuildBase   *string                    `yaml:"build-base,omitempty"`
	Version     *string                    `yaml:"version,omitempty"`
	Summary     string                     `yaml:"summary"`
	License     *string                    `yaml:"license,omitempty"`
	Description yamlBlockString            `yaml:"description"`
	AdoptInfo   *string                    `yaml:"adopt-info,omitempty"`
	Environment *orderedMap[string]        `yaml:"environment,omitempty"`
	Services    *orderedMap[pebbleService] `yaml:"services,omitempty"`
	Platforms   platform                   `yaml:"platforms"`
	Parts       orderedMap[part]           `yaml:"parts"`
	RunUser     *string                    `yaml:"run-user,omitempty"`
}

type pebbleService struct {
	Override   string `yaml:"override"`
	Startup    string `yaml:"startup"`
	Command    string `yaml:"command"`
	WorkingDir string `yaml:"working-dir"`
	UserID     *int   `yaml:"user-id,omitempty"`
}

type part struct {
	Plugin        *string          `yaml:"plugin,omitempty"`
	StagePackages []string         `yaml:"stage-packages,omitempty"`
	StageSnaps    []string         `yaml:"stage-snaps,omitempty"`
	BuildPackages []string         `yaml:"build-packages,omitempty"`
	BuildSnaps    []string         `yaml:"build-snaps,omitempty"`
	After         []string         `yaml:"after,omitempty"`
	Source        *string          `yaml:"source,omitempty"`
	SourceType    *string          `yaml:"source-type,omitempty"`
	SourceBranch  *string          `yaml:"source-branch,omitempty"`
	OverrideBuild *yamlBlockString `yaml:"override-build,omitempty"`
	OverridePrime *yamlBlockString `yaml:"override-prime,omitempty"`
}

type platform struct {
	AMD64 *string `yaml:"amd64"`
}

func ptr[T any](value T) *T {
	return &value
}

func fetchToolchainRockcraft(config util.UcnConfig) (rockcraft, error) {
	if config.Toolchain == nil || config.ToolchainVersion == nil {
		return rockcraft{}, errors.New("toolchain and toolchain-version are required")
	}
	url, err := getRockcraftURL(*config.Toolchain, *config.ToolchainVersion, config.UbuntuVersion)
	if err != nil {
		return rockcraft{}, err
	}
	if url == "" {
		return rockcraft{}, errors.New("no rockcraft.yaml found for toolchain")
	}

	response, err := http.Get(url)
	if err != nil {
		return rockcraft{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return rockcraft{}, fmt.Errorf("fetching %s: %s", url, response.Status)
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return rockcraft{}, err
	}
	var result rockcraft
	if err := yaml.Unmarshal(data, &result); err != nil {
		return rockcraft{}, err
	}
	return result, nil
}

func clearAdoptInfo(r *rockcraft) {
	if r.AdoptInfo == nil {
		return
	}
	r.Parts.set(*r.AdoptInfo, part{Plugin: ptr("nil")})
	r.AdoptInfo = nil
}

func mergeEnvironment(r *rockcraft, config util.UcnConfig) {
	if len(config.Environment.Vars) == 0 {
		return
	}
	if r.Environment == nil {
		r.Environment = &orderedMap[string]{}
	}
	for _, v := range config.Environment.Vars {
		r.Environment.set(v.Name, v.Value)
	}
}

func organizeScript(r rockcraft) string {
	const baseScript = `rm -f "$CRAFT_PART_INSTALL"/*.rock "$CRAFT_PART_INSTALL"/*.yaml
mkdir -p "$CRAFT_PART_INSTALL/app-orig"
for _f in "$CRAFT_PART_INSTALL"/*; do
  [ -e "$_f" ] || continue
  _b="$(basename "$_f")"
  [ "$_b" = "deps" ] && continue
  [ "$_b" = "app-orig" ] && continue
  mv "$_f" "$CRAFT_PART_INSTALL/app-orig/"
done`

	if r.RunUser == nil {
		return baseScript
	}
	user := *r.RunUser
	if user == "_daemon_" {
		user = "584792"
	}
	return fmt.Sprintf("%s\nchown -R %s:%s \"$CRAFT_PART_INSTALL/app-orig\"", baseScript, user, user)
}

func splitDeps(deps []string) (apt []string, snaps []string) {
	for _, dep := range deps {
		if strings.HasPrefix(dep, "snap:") {
			snaps = append(snaps, dep[5:])
		} else {
			apt = append(apt, dep)
		}
	}
	return apt, snaps
}

func addAppService(r *rockcraft, startCommand string) {
	lines := strings.Split(strings.TrimSpace(startCommand), "\n")
	last := len(lines) - 1
	command := strings.TrimSpace(lines[last])
	if command != "" && !strings.HasPrefix(command, "exec ") {
		lines[last] = "exec " + command
	}
	if r.Services == nil {
		r.Services = &orderedMap[pebbleService]{}
	}
	r.Services.set("app", pebbleService{
		Override:   "replace",
		Startup:    "disabled",
		Command:    "sh -e -c " + shellQuote(strings.Join(lines, "\n")),
		WorkingDir: "/app",
		UserID:     ptr(0),
	})
}

func addDeployService(r *rockcraft, startCommand string) {
	if r.Services == nil {
		r.Services = &orderedMap[pebbleService]{}
	}
	r.Services.set("app", pebbleService{
		Override:   "replace",
		Startup:    "enabled",
		Command:    strings.TrimSpace(startCommand),
		WorkingDir: "/app",
	})
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// ensureShell returns the binary to link as sh, or empty if sh already exists.
func ensureShell(r *rockcraft) string {
	for _, entry := range r.Parts.entries {
		for _, pkg := range entry.value.StagePackages {
			switch pkg {
			case "bash", "bash_bins", "dash", "dash_bins":
				return ""
			}
		}
		if entry.value.OverrideBuild != nil {
			script := string(*entry.value.OverrideBuild)
			if strings.Contains(script, "bash_bins") || strings.Contains(script, "dash_bins") {
				return ""
			}
		}
	}

	shellBuild := yamlBlockString(`craftctl default
mkdir -p "$CRAFT_PART_INSTALL/etc" "$CRAFT_PART_INSTALL/root"
if ! grep -q '^root:' "$CRAFT_PART_INSTALL/etc/passwd" 2>/dev/null; then
  printf 'root:x:0:0:root:/root:/bin/sh\n' >> "$CRAFT_PART_INSTALL/etc/passwd"
fi
if ! grep -q '^root:' "$CRAFT_PART_INSTALL/etc/group" 2>/dev/null; then
  printf 'root:x:0:\n' >> "$CRAFT_PART_INSTALL/etc/group"
fi`)
	r.Parts.set("shell", part{
		Plugin:        ptr("nil"),
		StagePackages: []string{"dash"},
		OverrideBuild: &shellBuild,
	})
	return "dash"
}

func runtimeBuildScript() yamlBlockString {
	return yamlBlockString(`craftctl default
cd "$CRAFT_PART_INSTALL"
# usrmerge: the base stages lib, bin, ... as symlinks into usr/, but
# debs may still ship real top-level dirs; fold them in to match
for d in bin sbin lib lib32 lib64; do
  if [ -d "$d" ] && [ ! -L "$d" ] && [ -L "$CRAFT_STAGE/$d" ]; then
    mkdir -p "usr/$d" && cp -a "$d/." "usr/$d/" && rm -rf "$d"
  fi
done
find . ! -type d | while read -r f; do
  if [ -e "$CRAFT_STAGE/$f" ] || [ -L "$CRAFT_STAGE/$f" ]; then rm -f "$f"; fi
done
for f in var/lock var/run; do
  if [ -e "$CRAFT_STAGE/$f" ] || [ -L "$CRAFT_STAGE/$f" ]; then rm -rf "$f"; fi
done`)
}

func createRockcraft(config util.UcnConfig) ([]byte, error) {
	r, err := fetchToolchainRockcraft(config)
	if err != nil {
		return nil, err
	}
	spec, err := loadToolchainSpec(*config.Toolchain)
	if err != nil {
		return nil, err
	}
	r.Name = config.Name + "-run"
	r.Version = ptr(config.Version)
	clearAdoptInfo(&r)
	mergeEnvironment(&r, config)
	addAppService(&r, config.Run.StartCommand)

	apt, snaps := splitDeps(config.Run.RuntimeDeps)
	if len(apt) > 0 || len(snaps) > 0 {
		runtimeBuild := runtimeBuildScript()
		r.Parts.set("runtime-deps", part{
			Plugin:        ptr("nil"),
			After:         r.Parts.keys(),
			StagePackages: apt,
			StageSnaps:    snaps,
			OverrideBuild: &runtimeBuild,
		})
	}
	shell := ensureShell(&r)
	override := spec.AppBuildPrefix
	if override != "" && !strings.HasSuffix(override, "\n") {
		override += "\n"
	}
	override += "craftctl default\n" + organizeScript(r)
	if shell != "" {
		override += `
mkdir -p "$CRAFT_PART_INSTALL/usr/bin"
ln -sf ` + shell + ` "$CRAFT_PART_INSTALL/usr/bin/sh"
if [ ! -L "$CRAFT_STAGE/bin" ]; then
  mkdir -p "$CRAFT_PART_INSTALL/bin"
  ln -sf /usr/bin/` + shell + ` "$CRAFT_PART_INSTALL/bin/sh"
fi`
	}
	overrideBuild := yamlBlockString(override)
	r.Parts.set("app", part{
		Plugin:        ptr("dump"),
		Source:        ptr("."),
		After:         r.Parts.keys(),
		OverrideBuild: &overrideBuild,
	})
	return yaml.Marshal(r)
}

func createDeployRockcraft(config util.UcnConfig) ([]byte, error) {
	deploy := config.Deploy
	if deploy == nil {
		return nil, errors.New("deploy configuration is required")
	}
	if strings.TrimSpace(deploy.StartCommand) == "" {
		return nil, errors.New("deploy start-command is required")
	}

	r, err := fetchToolchainRockcraft(config)
	if err != nil {
		return nil, err
	}
	r.Name = config.Name
	r.Version = ptr(config.Version)
	clearAdoptInfo(&r)
	mergeEnvironment(&r, config)
	addDeployService(&r, deploy.StartCommand)

	override := ""
	if deploy.BuildCommand != nil {
		override = *deploy.BuildCommand
		if override != "" && !strings.HasSuffix(override, "\n") {
			override += "\n"
		}
	}
	override += "craftctl default\n" + strings.ReplaceAll(organizeScript(r), "app-orig", "app")
	apt, snaps := splitDeps(deploy.BuildDeps)
	r.Parts.set("app", part{
		Plugin:        ptr("dump"),
		Source:        ptr("."),
		After:         r.Parts.keys(),
		BuildPackages: apt,
		BuildSnaps:    snaps,
		OverrideBuild: ptr(yamlBlockString(override)),
	})
	return yaml.Marshal(r)
}

func createTestRockcraft(config util.UcnConfig) ([]byte, error) {
	if config.Test == nil {
		return nil, errors.New("test configuration is required")
	}
	testConfig := config.Test
	r, err := fetchToolchainRockcraft(config)
	if err != nil {
		return nil, err
	}
	r.Name = config.Name + "-test"
	r.Version = ptr(config.Version)
	clearAdoptInfo(&r)
	if *config.Toolchain == "dotnet" {
		r.Base = "ubuntu@" + config.UbuntuVersion
		r.BuildBase = nil
		r.RunUser = nil
		r.Parts = orderedMap[part]{}
	}
	mergeEnvironment(&r, config)

	apt, snaps := splitDeps(config.Run.RuntimeDeps)
	runtimeBuild := runtimeBuildScript()
	r.Parts.set("test-runtime", part{
		Plugin:        ptr("nil"),
		After:         r.Parts.keys(),
		StagePackages: apt,
		StageSnaps:    snaps,
		OverrideBuild: &runtimeBuild,
	})

	var prefix strings.Builder
	for _, v := range config.Environment.Vars {
		tail := ""
		if v.Name == "PATH" {
			tail = ":$PATH"
		}
		fmt.Fprintf(&prefix, "export %s=%s%s\n", v.Name, v.Value, tail)
	}
	prefix.WriteString("export LD_LIBRARY_PATH=\"$CRAFT_STAGE/usr/lib/$(uname -m)-linux-gnu:$CRAFT_STAGE/usr/lib:$CRAFT_STAGE/lib/$(uname -m)-linux-gnu:$CRAFT_STAGE/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}\"\n")

	testCommand := "true"
	if testConfig.TestCommand != nil {
		testCommand = *testConfig.TestCommand
	}
	setupCommand := ""
	if testConfig.SetupCommand != nil {
		setupCommand = *testConfig.SetupCommand
	}
	shell := ""
	// The Ubuntu base used by .NET already includes a shell.
	if *config.Toolchain != "dotnet" {
		shell = ensureShell(&r)
	}
	override := prefix.String() + setupCommand + "\n" + testCommand + `
craftctl default
if [ -d /deps ]; then mkdir -p "$CRAFT_PART_INSTALL/deps" && cp -a /deps/. "$CRAFT_PART_INSTALL/deps/"; fi
` + organizeScript(r)
	if shell != "" {
		override += `
mkdir -p "$CRAFT_PART_INSTALL/usr/bin"
ln -sf ` + shell + ` "$CRAFT_PART_INSTALL/usr/bin/sh"
if [ ! -L "$CRAFT_STAGE/bin" ]; then
  mkdir -p "$CRAFT_PART_INSTALL/bin"
  ln -sf /usr/bin/` + shell + ` "$CRAFT_PART_INSTALL/bin/sh"
fi`
	}
	overrideBuild := yamlBlockString(override)
	r.Parts.set("app", part{
		Plugin:        ptr("dump"),
		Source:        ptr("."),
		After:         r.Parts.keys(),
		BuildPackages: testConfig.BuildDeps,
		OverrideBuild: &overrideBuild,
	})
	return yaml.Marshal(r)
}

func packImage(path string) error {
	util.Logf("info", "imager", "Creating rock image using the rockcraft.yaml")
	return util.RunShellCommandStreamed([]string{"rockcraft", "pack"}, 0)
}

func prepareImage(path, rockID string, clean bool, generate func() ([]byte, error), pack func(string) error) error {
	rockcraftPath := filepath.Join(path, "rockcraft.yaml")
	if !clean {
		if data, err := os.ReadFile(rockcraftPath); err == nil {
			var identity struct {
				Name      string  `yaml:"name"`
				Version   string  `yaml:"version"`
				AdoptInfo *string `yaml:"adopt-info"`
			}
			if err := yaml.Unmarshal(data, &identity); err != nil {
				return err
			}
			if identity.AdoptInfo == nil && !bytes.Contains(data, []byte("craftctl set version=")) &&
				identity.Name+"_"+identity.Version == rockID {
				rock, err := util.CheckForRock(path, rockID)
				if err != nil {
					return err
				}
				if rock != "" {
					util.Logf("info", "imager", "Reusing existing rockcraft.yaml and %s", rock)
					return nil
				}
				util.Logf("info", "imager", "Reusing existing rockcraft.yaml")
				return pack(path)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	rockcraftYAML, err := generate()
	if err != nil {
		return err
	}
	if err := os.WriteFile(rockcraftPath, rockcraftYAML, 0o644); err != nil {
		return err
	}
	return pack(path)
}

func CreateImage(path string, config util.UcnConfig, clean bool) error {
	return prepareImage(path, config.Name+"-run_"+config.Version, clean, func() ([]byte, error) {
		util.Logf("info", "imager", "Generating rockcraft.yaml")
		return createRockcraft(config)
	}, packImage)
}

func CreateDeployImage(path string, config util.UcnConfig, clean bool) error {
	return prepareImage(path, config.Name+"_"+config.Version, clean, func() ([]byte, error) {
		util.Logf("info", "imager", "Generating rockcraft.yaml for deploy image")
		return createDeployRockcraft(config)
	}, packImage)
}

func CreateTestImage(path string, config util.UcnConfig, clean bool) error {
	rockID := config.Name + "-test_" + config.Version
	if err := prepareImage(path, rockID, clean, func() ([]byte, error) {
		util.Logf("info", "imager", "Generating rockcraft.yaml for test image")
		return createTestRockcraft(config)
	}, packImage); err != nil {
		return err
	}

	rock, err := util.CheckForRock(path, rockID)
	if err != nil {
		return err
	}
	if rock == "" {
		fmt.Fprintf(os.Stderr, "No .rock file found in %s, skipping container run\n", path)
		return nil
	}
	return util.RunShellCommand([]string{
		"skopeo", "--insecure-policy", "copy",
		"oci-archive:" + rock,
		"docker-daemon:" + config.Name + "-test:" + config.Version,
	}, 0)
}
