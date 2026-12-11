package imager

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

type rockcraftRef struct {
	Release          string
	ToolchainVersion string
	UbuntuVersion    string
	URL              string
}

// ponytail: the first 100 branches is enough today; paginate if a repository grows past that.
var releaseName = regexp.MustCompile(`^(\d+(?:\.\d+)?)-(24\.04|26\.04)$`)

func discoverRockcrafts(toolchain string) ([]rockcraftRef, error) {
	spec, err := loadToolchainSpec(toolchain)
	if err != nil {
		return nil, err
	}
	return discoverRockcraftsFrom(spec.Discovery.URL, spec.RockcraftURL, spec.Discovery.ReleasePattern)
}

func discoverRockcraftsFrom(listURL, rockcraftURL, releasePattern string) ([]rockcraftRef, error) {
	pattern := releaseName
	if releasePattern != "" {
		var err error
		pattern, err = regexp.Compile(releasePattern)
		if err != nil {
			return nil, err
		}
	}
	response, err := http.Get(listURL)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("listing rock releases: %s", response.Status)
	}

	var entries []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entries); err != nil {
		return nil, err
	}

	projectName := ""
	if cwd, err := os.Getwd(); err == nil {
		projectName = filepath.Base(cwd)
	}
	var refs []rockcraftRef
	for _, entry := range entries {
		match := pattern.FindStringSubmatch(entry.Name)
		if match == nil {
			continue
		}
		values := templateValues{
			Release:          entry.Name,
			ToolchainVersion: match[1],
			UbuntuVersion:    match[2],
			ProjectName:      projectName,
		}
		url, err := renderTemplate(rockcraftURL, values)
		if err != nil {
			return nil, err
		}
		refs = append(refs, rockcraftRef{
			Release:          entry.Name,
			ToolchainVersion: match[1],
			UbuntuVersion:    match[2],
			URL:              url,
		})
	}
	return refs, nil
}

func getRockcraftURL(toolchain, toolchainVersion, ubuntuVersion string) (string, error) {
	refs, err := discoverRockcrafts(toolchain)
	if err != nil {
		return "", err
	}
	for _, ref := range refs {
		if ref.ToolchainVersion == toolchainVersion && ref.UbuntuVersion == ubuntuVersion {
			return ref.URL, nil
		}
	}
	return "", nil
}
