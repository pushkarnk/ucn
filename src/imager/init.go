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
	if _, ok := toolchainSpecs[toolchain]; !ok {
		return fmt.Errorf("unsupported toolchain %q", toolchain)
	}
	refs, err := discoverRockcrafts(toolchain)
	if err != nil {
		return err
	}
	return initConfig(os.Stdin, os.Stdout, ".", toolchain, refs)
}

func initConfig(in io.Reader, out io.Writer, dir, toolchain string, refs []rockcraftRef) error {
	if len(refs) == 0 {
		return fmt.Errorf("no supported %s rockcrafts found", toolchainSpecs[toolchain].displayName)
	}

	spec := toolchainSpecs[toolchain]
	defaultChoice := defaultRockcraft(refs)
	fmt.Fprintf(out, "Available %s rocks:\n", spec.displayName)
	for i, ref := range refs {
		suffix := ""
		if i == defaultChoice {
			suffix = " (default)"
		}
		fmt.Fprintf(out, "%d) %s %s on Ubuntu %s%s\n", i+1, spec.displayName, ref.ToolchainVersion, ref.UbuntuVersion, suffix)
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

	fmt.Fprintf(out, "Created %s for %s %s on Ubuntu %s\n", path, spec.displayName, ref.ToolchainVersion, ref.UbuntuVersion)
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
	absoluteDir, err := filepath.Abs(dir)
	if err != nil {
		return util.UcnConfig{}, err
	}
	name := filepath.Base(absoluteDir)
	config := util.UcnConfig{
		Name:             name,
		Version:          "0.1",
		Summary:          toolchainSpecs[toolchain].displayName + " application",
		UbuntuVersion:    ref.UbuntuVersion,
		Toolchain:        ptr(toolchain),
		ToolchainVersion: ptr(ref.ToolchainVersion),
	}

	switch toolchain {
	case "go":
		goDefaults(&config, ref)
	case "rust":
		rustDefaults(&config, ref)
	case "java":
		buildFile, err := detectJavaBuildFile(dir)
		if err != nil {
			return util.UcnConfig{}, err
		}
		if buildFile == "pom.xml" {
			util.Logf("info", "imager", "Detected Maven project (%s)", buildFile)
			mavenDefaults(&config, name, ref)
		} else {
			util.Logf("info", "imager", "Detected Gradle project (%s)", buildFile)
			gradleDefaults(&config, dir, buildFile, ref)
		}
	case "dotnet":
		dotnetDefaults(&config, dir, name, ref)
	case "python":
		pythonDefaults(&config, name)
	case "ruby":
		rubyDefaults(&config)
	case "node":
		nodeDefaults(&config)
	case "php":
		phpDefaults(&config, ref)
	default:
		return util.UcnConfig{}, fmt.Errorf("unsupported toolchain %q", toolchain)
	}
	return config, nil
}

func goDefaults(config *util.UcnConfig, ref rockcraftRef) {
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "GOMODCACHE", Value: "/deps/pkg/mod"},
		{Name: "GOCACHE", Value: "/tmp/go-build"},
	}}
	// Restore standard-library test fixtures pruned by the Go rock.
	config.Run = util.RunConfig{
		RuntimeDeps:  []string{"golang-" + ref.ToolchainVersion + "-src"},
		SetupCommand: ptr("go mod download\n"),
		StartCommand: "go run .",
		Watch: &util.WatchConfig{
			Paths:  []string{"."},
			Ignore: []string{"bin"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"ca-certificates"},
		SetupCommand: ptr("go mod download\n"),
		TestCommand:  ptr("go test ./..."),
	}
}

func rustDefaults(config *util.UcnConfig, ref rockcraftRef) {
	runtimeDeps := []string{"cargo", "rustc", "gcc"}
	if ref.ToolchainVersion != "1.75" {
		runtimeDeps[0] += "-" + ref.ToolchainVersion
		runtimeDeps[1] += "-" + ref.ToolchainVersion
	}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "CARGO_HOME", Value: "/deps"},
		{Name: "CARGO_TARGET_DIR", Value: "/tmp/target"},
		{Name: "CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_LINKER", Value: "gcc"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr("apt update\napt install -y ca-certificates gcc\ncargo fetch\n"),
		StartCommand: "cargo run --offline",
		Watch: &util.WatchConfig{
			Paths:  []string{"src", "Cargo.toml"},
			Ignore: []string{"target"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"ca-certificates"},
		SetupCommand: ptr("cargo fetch\n"),
		TestCommand:  ptr("cargo test --offline"),
	}
}

func detectJavaBuildFile(dir string) (string, error) {
	for _, name := range []string{"pom.xml", "build.gradle", "build.gradle.kts"} {
		_, err := os.Stat(filepath.Join(dir, name))
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", errors.New("cannot detect Java build system: expected pom.xml, build.gradle, or build.gradle.kts")
}

func mavenDefaults(config *util.UcnConfig, name string, ref rockcraftRef) {
	javaHome := "/usr/lib/jvm/java-" + ref.ToolchainVersion + "-openjdk-amd64"
	runtimeDeps := []string{"maven"}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "JAVA_HOME", Value: javaHome},
		{Name: "PATH", Value: "/usr/share/maven/bin/:" + javaHome + "/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr("mvn -B -Dmaven.repo.local=/deps package\n"),
		StartCommand: "mvn -B -Dmaven.repo.local=/deps -o package -DskipTests\njava -cp target/" + name + ".jar com.example.App",
		Watch: &util.WatchConfig{
			Paths:  []string{"src", "pom.xml"},
			Ignore: []string{"target"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"maven", "ca-certificates", "ca-certificates-java"},
		SetupCommand: ptr("mvn -B -Dmaven.repo.local=/deps test\n"),
		TestCommand:  ptr("mvn -B -Dmaven.repo.local=/deps -o test"),
	}
}

func gradleDefaults(config *util.UcnConfig, dir, buildFile string, ref rockcraftRef) {
	gradle := "gradle"
	if _, err := os.Stat(filepath.Join(dir, "gradlew")); err == nil {
		gradle = "./gradlew"
	}
	javaHome := "/usr/lib/jvm/java-" + ref.ToolchainVersion + "-openjdk-amd64"
	runtimeDeps := []string{}
	buildDeps := []string{"ca-certificates", "ca-certificates-java"}
	if gradle == "gradle" {
		runtimeDeps = []string{"gradle"}
		buildDeps = append([]string{"gradle"}, buildDeps...)
	}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "JAVA_HOME", Value: javaHome},
		{Name: "GRADLE_USER_HOME", Value: "/deps"},
		{Name: "PATH", Value: javaHome + "/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr(gradle + " -g /deps --no-daemon test\n"),
		StartCommand: gradle + " -g /deps --no-daemon --offline run",
		Watch: &util.WatchConfig{
			Paths:  []string{"src", buildFile},
			Ignore: []string{"build", ".gradle"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    buildDeps,
		SetupCommand: ptr(gradle + " -g /deps --no-daemon test\n"),
		TestCommand:  ptr(gradle + " -g /deps --no-daemon --offline cleanTest test"),
	}
}

func dotnetDefaults(config *util.UcnConfig, dir, name string, ref rockcraftRef) {
	major := strings.Split(ref.ToolchainVersion, ".")[0]
	startCommand := "dotnet run --no-restore"
	if projects, _ := filepath.Glob(filepath.Join(dir, "*.csproj")); len(projects) == 0 {
		startCommand = "dotnet run --project " + dotnetProjectName(name) + " --no-restore"
	}
	runtimeDeps := []string{"dotnet" + major, "aspnetcore-runtime-" + ref.ToolchainVersion}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "NUGET_PACKAGES", Value: "/deps"},
		{Name: "DOTNET_ROOT", Value: "/usr/lib/dotnet"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr("dotnet restore\n"),
		StartCommand: startCommand,
		Watch: &util.WatchConfig{
			Paths:  []string{"."},
			Ignore: []string{"bin", "obj"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"ca-certificates"},
		SetupCommand: ptr("dotnet restore\n"),
		TestCommand:  ptr("dotnet test --no-restore"),
	}
}

func dotnetProjectName(name string) string {
	var project strings.Builder
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' }) {
		project.WriteString(strings.ToUpper(part[:1]))
		project.WriteString(part[1:])
	}
	return project.String()
}

func phpDefaults(config *util.UcnConfig, ref rockcraftRef) {
	runtimeDeps := []string{"composer", "php-zip", "php-intl", "php-mbstring", "php-curl", "unzip", "coreutils", "ca-certificates"}
	setup := "mkdir -p /deps/conf.d /deps/tmp\nprintf 'extension=curl\\nextension=intl\\nextension=mbstring\\nextension=zip\\n' > /deps/conf.d/extensions.ini\ncomposer install\n"
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "COMPOSER_ALLOW_SUPERUSER", Value: "1"},
		{Name: "COMPOSER_HOME", Value: "/deps"},
		{Name: "COMPOSER_ROOT_VERSION", Value: config.Version},
		{Name: "COMPOSER_VENDOR_DIR", Value: "/deps/vendor"},
		{Name: "PHP_INI_SCAN_DIR", Value: "/etc/php/" + ref.ToolchainVersion + "/cli/conf.d:/deps/conf.d"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr(setup),
		StartCommand: "php -S 0.0.0.0:${PORT:-8080} -t public",
		Watch: &util.WatchConfig{
			Paths:  []string{"."},
			Ignore: []string{"vendor"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"composer", "php-zip", "php-intl", "php-mbstring", "php-curl", "unzip", "ca-certificates"},
		SetupCommand: ptr(setup),
		TestCommand:  ptr("composer test"),
	}
}

func nodeDefaults(config *util.UcnConfig) {
	runtimeDeps := []string{"npm", "coreutils"}
	setup := "mkdir -p /deps\ncp package.json /deps/\nif [ -f package-lock.json ]; then cp package-lock.json /deps/; fi\nnpm install --prefix /deps\n"
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "NPM_CONFIG_CACHE", Value: "/deps/cache"},
		{Name: "NODE_PATH", Value: "/deps/node_modules"},
		{Name: "PATH", Value: "/deps/node_modules/.bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr(setup),
		StartCommand: "npm start",
		Watch: &util.WatchConfig{
			Paths:  []string{"."},
			Ignore: []string{"node_modules"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"npm", "ca-certificates"},
		SetupCommand: ptr(setup),
		TestCommand:  ptr("npm test"),
	}
}

func rubyDefaults(config *util.UcnConfig) {
	runtimeDeps := []string{"ruby-bundler", "coreutils", "ca-certificates"}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "BUNDLE_PATH", Value: "/deps"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr("bundle install\n"),
		StartCommand: "bundle exec rackup -s webrick -o 0.0.0.0 -p ${PORT:-8080}",
		Watch: &util.WatchConfig{
			Paths:  []string{"."},
			Ignore: []string{".bundle", "vendor"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"ruby-bundler", "ca-certificates"},
		SetupCommand: ptr("bundle install\n"),
		TestCommand:  ptr("bundle exec rspec"),
	}
}

func pythonDefaults(config *util.UcnConfig, name string) {
	runtimeDeps := []string{"python3-pip", "python3-venv"}
	config.Environment = util.EnvVars{Vars: []util.EnvVar{
		{Name: "PYTHONPATH", Value: "src:/deps/site"},
	}}
	config.Run = util.RunConfig{
		RuntimeDeps:  runtimeDeps,
		SetupCommand: ptr("python3 -m pip download -d /deps --only-binary :all: '.[test]'\npython3 -m venv .venv\n.venv/bin/pip install -e '.[test]' --find-links /deps\n"),
		StartCommand: ".venv/bin/" + name,
		Watch: &util.WatchConfig{
			Paths:  []string{"src", "tests", "pyproject.toml"},
			Ignore: []string{".venv", ".pytest_cache", "__pycache__"},
		},
	}
	config.Test = &util.TestConfig{
		BuildDeps:    []string{"ca-certificates"},
		SetupCommand: ptr("python3 -m pip install --target /deps/site '.[test]'"),
		TestCommand:  ptr("python3 -m pytest -v"),
	}
}
