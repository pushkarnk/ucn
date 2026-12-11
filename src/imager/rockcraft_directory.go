package imager

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
)

type rockcraftRef struct {
	ToolchainVersion string
	UbuntuVersion    string
	URL              string
}

type toolchainSpec struct {
	displayName string
	listURL     string
	rawBaseURL  string
	filename    string
}

var toolchainSpecs = map[string]toolchainSpec{
	"go": {
		displayName: "Go",
		listURL:     "https://api.github.com/repos/canonical/golang-rock/contents/go-rock?ref=main",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/golang-rock/main/go-rock/",
		filename:    "rockcraft.yaml",
	},
	"rust": {
		displayName: "Rust",
		listURL:     "https://api.github.com/repos/canonical/rust-rock/branches?per_page=100",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/rust-rock/refs/heads/",
		filename:    "rockcraft.yaml",
	},
	"java": {
		displayName: "Java",
		listURL:     "https://api.github.com/repos/canonical/jdk-rock/contents/jdk?ref=main",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/jdk-rock/main/jdk/",
		filename:    "rockcraft.yaml",
	},
	"dotnet": {
		displayName: ".NET",
		listURL:     "https://api.github.com/repos/pushkarnk/dotnet-rocks/contents/dotnet-sdk-chiseled?ref=main",
		rawBaseURL:  "https://raw.githubusercontent.com/pushkarnk/dotnet-rocks/main/dotnet-sdk-chiseled/",
		filename:    "rockcraft.yml",
	},
	"python": {
		displayName: "Python",
		listURL:     "https://api.github.com/repos/canonical/python-rock/branches?per_page=100",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/python-rock/refs/heads/",
		filename:    "rockcraft.yaml",
	},
	"ruby": {
		displayName: "Ruby",
		listURL:     "https://api.github.com/repos/canonical/ruby-rock/branches?per_page=100",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/ruby-rock/refs/heads/",
		filename:    "rockcraft.yaml",
	},
	"node": {
		displayName: "Node.js",
		listURL:     "https://api.github.com/repos/canonical/node-rock/branches?per_page=100",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/node-rock/refs/heads/",
		filename:    "rockcraft.yaml",
	},
	"php": {
		displayName: "PHP",
		listURL:     "https://api.github.com/repos/canonical/php-rock/branches?per_page=100",
		rawBaseURL:  "https://raw.githubusercontent.com/canonical/php-rock/refs/heads/",
		filename:    "rockcraft.yaml",
	},
}

// ponytail: the first 100 branches is enough today; paginate if a repository grows past that.
var releaseName = regexp.MustCompile(`^(\d+(?:\.\d+)?)-(24\.04|26\.04)$`)

func discoverRockcrafts(toolchain string) ([]rockcraftRef, error) {
	spec, ok := toolchainSpecs[toolchain]
	if !ok {
		return nil, fmt.Errorf("unsupported toolchain %q", toolchain)
	}
	return discoverRockcraftsFrom(spec.listURL, spec.rawBaseURL, spec.filename)
}

func discoverRockcraftsFrom(listURL, rawBaseURL, filename string) ([]rockcraftRef, error) {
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

	var refs []rockcraftRef
	for _, entry := range entries {
		match := releaseName.FindStringSubmatch(entry.Name)
		if match == nil {
			continue
		}
		refs = append(refs, rockcraftRef{
			ToolchainVersion: match[1],
			UbuntuVersion:    match[2],
			URL:              rawBaseURL + entry.Name + "/" + filename,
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
