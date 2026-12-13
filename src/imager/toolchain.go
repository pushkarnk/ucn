package imager

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/pushkarnk/ucn/src/util"
	"gopkg.in/yaml.v3"
)

//go:embed toolchains/*.yaml
var builtInToolchains embed.FS

type discoverySpec struct {
	Type           string `yaml:"type"`
	URL            string `yaml:"url"`
	ReleasePattern string `yaml:"release-pattern,omitempty"`
}

type toolchainSpec struct {
	DisplayName    string             `yaml:"display-name"`
	Discovery      discoverySpec      `yaml:"discovery"`
	RockcraftURL   string             `yaml:"rockcraft-url"`
	AppBuildPrefix string             `yaml:"app-build-prefix,omitempty"`
	Environment    util.EnvVars       `yaml:"environment,omitempty"`
	Run            *util.RunConfig    `yaml:"run,omitempty"`
	Test           *util.TestConfig   `yaml:"test,omitempty"`
	Deploy         *util.DeployConfig `yaml:"deploy,omitempty"`
	raw            []byte             `yaml:"-"`
}

type templateValues struct {
	Release          string
	ToolchainVersion string
	UbuntuVersion    string
	ProjectName      string
}

func (v templateValues) ToolchainMajor() string {
	return strings.SplitN(v.ToolchainVersion, ".", 2)[0]
}

func (v templateValues) PascalProjectName() string {
	var project strings.Builder
	for _, part := range strings.FieldsFunc(v.ProjectName, func(r rune) bool { return r == '-' || r == '_' }) {
		project.WriteString(strings.ToUpper(part[:1]))
		project.WriteString(part[1:])
	}
	return project.String()
}

func loadToolchainSpec(toolchain string) (toolchainSpec, error) {
	data, err := readToolchainTemplate(toolchain)
	if err != nil {
		return toolchainSpec{}, err
	}
	var spec toolchainSpec
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&spec); err != nil {
		return toolchainSpec{}, fmt.Errorf("parsing %s toolchain template: %w", toolchain, err)
	}
	if _, err := template.New(toolchain).Parse(string(data)); err != nil {
		return toolchainSpec{}, fmt.Errorf("parsing %s toolchain template expressions: %w", toolchain, err)
	}
	if spec.DisplayName == "" || spec.Discovery.URL == "" || spec.RockcraftURL == "" {
		return toolchainSpec{}, errors.New("toolchain template requires display-name, discovery.url, and rockcraft-url")
	}
	if spec.Discovery.Type != "branches" && spec.Discovery.Type != "directory" {
		return toolchainSpec{}, fmt.Errorf("unsupported discovery type %q", spec.Discovery.Type)
	}
	if spec.Discovery.ReleasePattern != "" {
		pattern, err := regexp.Compile(spec.Discovery.ReleasePattern)
		if err != nil {
			return toolchainSpec{}, err
		}
		if pattern.NumSubexp() < 2 {
			return toolchainSpec{}, errors.New("release-pattern must capture toolchain and Ubuntu versions")
		}
	}
	spec.raw = data
	return spec, nil
}

func readToolchainTemplate(toolchain string) ([]byte, error) {
	if toolchain == "golang" {
		toolchain = "go"
	}
	name := toolchain + ".yaml"
	paths := []string{filepath.Join(".ucn", "toolchains", name)}
	if configDir, err := os.UserConfigDir(); err == nil {
		paths = append(paths, filepath.Join(configDir, "ucn", "toolchains", name))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	data, err := builtInToolchains.ReadFile("toolchains/" + name)
	if err != nil {
		return nil, fmt.Errorf("unsupported toolchain %q", toolchain)
	}
	return data, nil
}

func (spec toolchainSpec) render(values templateValues) (toolchainSpec, error) {
	text, err := renderTemplate(string(spec.raw), values)
	if err != nil {
		return toolchainSpec{}, err
	}
	var rendered toolchainSpec
	if err := yaml.Unmarshal([]byte(text), &rendered); err != nil {
		return toolchainSpec{}, err
	}
	rendered.raw = []byte(text)
	return rendered, nil
}

func renderTemplate(text string, values templateValues) (string, error) {
	tmpl, err := template.New("toolchain").Parse(text)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := tmpl.Execute(&output, values); err != nil {
		return "", err
	}
	return output.String(), nil
}
