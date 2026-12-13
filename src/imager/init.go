package imager

import (
	"bufio"
	"errors"
	"fmt"
	goversion "go/version"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pushkarnk/ucn/src/util"
	"gopkg.in/yaml.v3"
)

func InitConfig(toolchain string) error {
	refs, err := discoverRockcrafts(toolchain)
	if err != nil {
		return err
	}
	return initConfig(os.Stdin, os.Stdout, ".", toolchain, refs)
}

func initConfig(in io.Reader, out io.Writer, dir, toolchain string, refs []rockcraftRef) error {
	spec, err := loadToolchainSpec(toolchain)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return fmt.Errorf("no supported %s rockcrafts found", spec.DisplayName)
	}

	defaultChoice := defaultRockcraft(refs)
	fmt.Fprintf(out, "Available %s rocks:\n", spec.DisplayName)
	for i, ref := range refs {
		suffix := ""
		if i == defaultChoice {
			suffix = " (default)"
		}
		fmt.Fprintf(out, "%d) %s %s on Ubuntu %s%s\n", i+1, spec.DisplayName, ref.ToolchainVersion, ref.UbuntuVersion, suffix)
	}
	fmt.Fprintf(out, "Selection [%d]: ", defaultChoice+1)

	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	choice := defaultChoice
	if answer = strings.TrimSpace(answer); answer != "" {
		selection, err := strconv.Atoi(answer)
		if err != nil || selection < 1 || selection > len(refs) {
			return fmt.Errorf("invalid selection %q", answer)
		}
		choice = selection - 1
	}

	ref := refs[choice]
	config, err := defaultConfig(toolchain, dir, ref)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(config)
	if err != nil {
		return err
	}

	path := filepath.Join(dir, "ucn.yaml")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return errors.New("ucn.yaml already exists")
	}
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	fmt.Fprintf(out, "Created %s for %s %s on Ubuntu %s\n", path, spec.DisplayName, ref.ToolchainVersion, ref.UbuntuVersion)
	return nil
}

func defaultRockcraft(refs []rockcraftRef) int {
	best := -1
	for i, ref := range refs {
		if ref.UbuntuVersion != "24.04" {
			continue
		}
		if best == -1 || goversion.Compare("go"+ref.ToolchainVersion, "go"+refs[best].ToolchainVersion) > 0 {
			best = i
		}
	}
	if best == -1 {
		return 0
	}
	return best
}

func defaultConfig(toolchain, dir string, ref rockcraftRef) (util.UcnConfig, error) {
	spec, err := loadToolchainSpec(toolchain)
	if err != nil {
		return util.UcnConfig{}, err
	}
	absoluteDir, err := filepath.Abs(dir)
	if err != nil {
		return util.UcnConfig{}, err
	}
	name := filepath.Base(absoluteDir)
	config := util.UcnConfig{
		Name:             name,
		Version:          "0.1",
		Summary:          spec.DisplayName + " application",
		UbuntuVersion:    ref.UbuntuVersion,
		Toolchain:        ptr(toolchain),
		ToolchainVersion: ptr(ref.ToolchainVersion),
	}
	if spec.Run == nil {
		return util.UcnConfig{}, fmt.Errorf("toolchain template %q requires run defaults", toolchain)
	}

	release := ref.Release
	if release == "" {
		release = ref.ToolchainVersion + "-" + ref.UbuntuVersion
	}
	rendered, err := spec.render(templateValues{
		Release:          release,
		ToolchainVersion: ref.ToolchainVersion,
		UbuntuVersion:    ref.UbuntuVersion,
		ProjectName:      name,
	})
	if err != nil {
		return util.UcnConfig{}, err
	}
	config.Environment = rendered.Environment
	config.Run = *rendered.Run
	config.Test = rendered.Test
	config.Deploy = rendered.Deploy
	return config, nil
}
