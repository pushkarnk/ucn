package deployer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pushkarnk/ucn/src/util"
)

func TestPrepareKustomizationDefault(t *testing.T) {
	dir := t.TempDir()
	config := util.UcnConfig{
		Name:    "app",
		Version: "0.1",
		Deployment: &util.DeploymentConfig{
			Kustomize: &util.KustomizeConfig{Port: 8080},
		},
	}
	if err := prepareKustomization(dir, config, "localhost:32000/app", ""); err != nil {
		t.Fatal(err)
	}

	overlay := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "kustomization.yaml"))
	for _, want := range []string{
		"namespace: default",
		"  - base",
		"includeSelectors: false",
		"includeTemplates: false",
		"app.kubernetes.io/managed-by: ucn",
		"app.kubernetes.io/name: app",
		`app.kubernetes.io/version: "0.1"`,
		"name: app",
		"newName: localhost:32000/app",
		`newTag: "0.1"`,
	} {
		if !strings.Contains(overlay, want) {
			t.Errorf("overlay does not contain %q:\n%s", want, overlay)
		}
	}
	deployment := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "base", "deployment.yaml"))
	for _, want := range []string{"kind: Deployment", "name: app", "image: app:0.1", "containerPort: 8080"} {
		if !strings.Contains(deployment, want) {
			t.Errorf("deployment does not contain %q:\n%s", want, deployment)
		}
	}
	service := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "base", "service.yaml"))
	for _, want := range []string{"kind: Service", "type: ClusterIP", "port: 8080", "targetPort: http"} {
		if !strings.Contains(service, want) {
			t.Errorf("service does not contain %q:\n%s", want, service)
		}
	}
}

func TestPrepareKustomizationCopiesCustomDescriptors(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "descriptors")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	original := []byte(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - deployment.yaml
images:
  - name: app
    newTag: old
`)
	if err := os.WriteFile(filepath.Join(source, "kustomization.yaml"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	deployment := []byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: app\n")
	if err := os.WriteFile(filepath.Join(source, "deployment.yaml"), deployment, 0o644); err != nil {
		t.Fatal(err)
	}

	config := util.UcnConfig{Name: "app", Version: "0.1"}
	if err := prepareKustomization(dir, config, "localhost:32000/app", source); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(source, "kustomization.yaml")); got != string(original) {
		t.Fatalf("source kustomization was modified:\n%s", got)
	}
	if got := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "base", "kustomization.yaml")); got != string(original) {
		t.Fatalf("copied kustomization differs:\n%s", got)
	}
	if got := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "base", "deployment.yaml")); got != string(deployment) {
		t.Fatalf("copied deployment differs:\n%s", got)
	}
	overlay := readTestFile(t, filepath.Join(dir, kustomizeDirectory, "kustomization.yaml"))
	if !strings.Contains(overlay, "newName: localhost:32000/app") || !strings.Contains(overlay, `newTag: "0.1"`) {
		t.Fatalf("overlay does not override the image:\n%s", overlay)
	}
}

func TestPrepareKustomizationRequiresPort(t *testing.T) {
	err := prepareKustomization(t.TempDir(), util.UcnConfig{Name: "app", Version: "0.1"}, "localhost:32000/app", "")
	if err == nil || !strings.Contains(err.Error(), "deployment.kustomize.port is required") {
		t.Fatalf("missing port error = %v", err)
	}
}

func TestDeployAtRegistry(t *testing.T) {
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v2/" {
			t.Errorf("registry path = %q", request.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer registry.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rockcraft.yaml"), []byte("name: app\nversion: \"0.1\"\nsummary: existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app_0.1_amd64.rock"), []byte("rock"), 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := fakeCommands(t, dir, "skopeo", "microk8s")
	config := util.UcnConfig{
		Name:    "app",
		Version: "0.1",
		Deployment: &util.DeploymentConfig{
			Kustomize: &util.KustomizeConfig{Port: 8080},
		},
	}
	if err := deployAtRegistry(dir, config, "", registry.URL, "localhost:32000"); err != nil {
		t.Fatal(err)
	}

	want := "skopeo --insecure-policy copy --dest-tls-verify=false " +
		"oci-archive:" + filepath.Join(dir, "app_0.1_amd64.rock") + " docker://localhost:32000/app:0.1\n" +
		"microk8s kubectl apply -k " + filepath.Join(dir, kustomizeDirectory) + "\n"
	if got := readTestFile(t, logPath); got != want {
		t.Fatalf("commands =\n%s\nwant:\n%s", got, want)
	}
}

func TestRegistryFailureStopsDeploy(t *testing.T) {
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer registry.Close()
	dir := t.TempDir()
	logPath := fakeCommands(t, dir, "skopeo", "microk8s")

	err := deployAtRegistry(dir, util.UcnConfig{Name: "app", Version: "0.1"}, "", registry.URL, "localhost:32000")
	if err == nil || !strings.Contains(err.Error(), "local registry") {
		t.Fatalf("registry error = %v", err)
	}
	if _, statErr := os.Stat(logPath); !os.IsNotExist(statErr) {
		t.Fatalf("commands ran after registry failure: %v", statErr)
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name      string
		resources string
		pods      string
		notFound  bool
		wantState string
	}{
		{
			name: "active",
			resources: `{"items":[
				{"kind":"Service","metadata":{"name":"app"},"spec":{"clusterIP":"10.152.183.124","ports":[{"port":8080}]}},
				{"kind":"Deployment","metadata":{"name":"app","generation":2},"spec":{"replicas":1,"selector":{"matchLabels":{"app.kubernetes.io/name":"app"}},"template":{"spec":{"containers":[{"image":"localhost:32000/app:0.1"}]}}},"status":{"observedGeneration":2,"updatedReplicas":1,"readyReplicas":1,"availableReplicas":1}}
			]}`,
			wantState: "active",
		},
		{
			name: "container failure",
			resources: `{"items":[
				{"kind":"Service","metadata":{"name":"app"},"spec":{"clusterIP":"10.152.183.124","ports":[{"port":8080}]}},
				{"kind":"Deployment","metadata":{"name":"app","generation":3},"spec":{"replicas":1,"selector":{"matchLabels":{"app.kubernetes.io/name":"app"}},"template":{"spec":{"containers":[{"image":"localhost:32000/app:0.1"}]}}},"status":{"observedGeneration":2,"updatedReplicas":1,"readyReplicas":0,"availableReplicas":0}}
			]}`,
			pods:      `{"items":[{"status":{"phase":"Running","containerStatuses":[{"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}]}`,
			wantState: "CrashLoopBackOff",
		},
		{
			name:      "not found",
			notFound:  true,
			wantState: "NotFound",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			directory := filepath.Join(dir, kustomizeDirectory)
			if err := os.MkdirAll(directory, 0o755); err != nil {
				t.Fatal(err)
			}
			values := templateValues{Name: "app", Version: "0.1", Repository: "localhost:32000/app"}
			if err := writeTemplate(filepath.Join(directory, "kustomization.yaml"), overlayKustomization, values); err != nil {
				t.Fatal(err)
			}
			logPath := fakeCommands(t, dir, "microk8s")
			script := `#!/bin/sh
printf '%s\n' "microk8s $*" >> "$UCN_COMMAND_LOG"
if [ "$UCN_TEST_NOT_FOUND" = "1" ]; then
  printf '%s\n' 'Error from server (NotFound): services "app" not found' >&2
  exit 1
fi
case "$*" in
  "kubectl get -k "*)
    printf '%s\n' "$UCN_TEST_RESOURCES"
    ;;
  "kubectl get pods "*)
    printf '%s\n' "$UCN_TEST_PODS"
    ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "test-bin", "microk8s"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("UCN_TEST_RESOURCES", test.resources)
			t.Setenv("UCN_TEST_PODS", test.pods)
			t.Setenv("UCN_TEST_NOT_FOUND", "")
			if test.notFound {
				t.Setenv("UCN_TEST_NOT_FOUND", "1")
			}

			output, err := captureStdout(t, func() error { return Status(dir) })
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(output), "\n")
			if len(lines) != 2 {
				t.Fatalf("status output has %d lines, want 2:\n%s", len(lines), output)
			}
			if got := strings.Join(strings.Fields(lines[0]), " "); got != "APP NAME VERSION IP ADDRESS PORT STATUS" {
				t.Errorf("header = %q", got)
			}
			ipAddress, port := "10.152.183.124", "8080"
			if test.notFound {
				ipAddress, port = "<none>", "<none>"
			}
			wantRow := "app 0.1 " + ipAddress + " " + port + " " + test.wantState
			if got := strings.Join(strings.Fields(lines[1]), " "); got != wantRow {
				t.Errorf("row = %q, want %q", got, wantRow)
			}

			wantLog := "microk8s kubectl get -k " + directory + " -o json\n"
			if test.pods != "" {
				wantLog += "microk8s kubectl get pods -l app.kubernetes.io/name=app -o json\n"
			}
			if got := readTestFile(t, logPath); got != wantLog {
				t.Fatalf("status commands =\n%s\nwant:\n%s", got, wantLog)
			}
		})
	}
}

func TestStop(t *testing.T) {
	dir := t.TempDir()
	directory := filepath.Join(dir, kustomizeDirectory)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "kustomization.yaml"), []byte(baseKustomization), 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := fakeCommands(t, dir, "microk8s")
	if err := Stop(dir); err != nil {
		t.Fatal(err)
	}
	want := "microk8s kubectl delete -k " + directory + "\n"
	if got := readTestFile(t, logPath); got != want {
		t.Fatalf("stop command = %q, want %q", got, want)
	}
}

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = writer
	defer func() {
		os.Stdout = oldStdout
		reader.Close()
		writer.Close()
	}()
	callErr := fn()
	os.Stdout = oldStdout
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output), callErr
}

func fakeCommands(t *testing.T, dir string, names ...string) string {
	t.Helper()
	bin := filepath.Join(dir, "test-bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "commands.log")
	for _, name := range names {
		script := "#!/bin/sh\nprintf '%s\\n' \"" + name + " $*\" >> \"$UCN_COMMAND_LOG\"\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("UCN_COMMAND_LOG", logPath)
	return logPath
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
