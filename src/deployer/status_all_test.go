package deployer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusAll(t *testing.T) {
	dir := t.TempDir()
	logPath := fakeCommands(t, dir, "microk8s")
	resources := `{"items":[
		{"kind":"Service","metadata":{"name":"go-sample","namespace":"default","labels":{"app.kubernetes.io/managed-by":"ucn","app.kubernetes.io/name":"go-sample","app.kubernetes.io/version":"0.1"}},"spec":{"clusterIP":"10.0.0.1","ports":[{"port":8080}]}},
		{"kind":"Deployment","metadata":{"name":"go-sample","namespace":"default","generation":1,"labels":{"app.kubernetes.io/managed-by":"ucn","app.kubernetes.io/name":"go-sample","app.kubernetes.io/version":"0.1"}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"go"}},"template":{"spec":{"containers":[{"image":"localhost:32000/go-sample:0.1"}]}}},"status":{"observedGeneration":1,"updatedReplicas":1,"readyReplicas":1,"availableReplicas":1}},
		{"kind":"Service","metadata":{"name":"pip-sample","namespace":"backend","labels":{"app.kubernetes.io/managed-by":"ucn","app.kubernetes.io/name":"pip-sample","app.kubernetes.io/version":"0.2"}},"spec":{"clusterIP":"10.0.0.2","ports":[{"port":9090}]}},
		{"kind":"Deployment","metadata":{"name":"pip-sample","namespace":"backend","generation":1,"labels":{"app.kubernetes.io/managed-by":"ucn","app.kubernetes.io/name":"pip-sample","app.kubernetes.io/version":"0.2"}},"spec":{"replicas":1,"selector":{"matchLabels":{"app":"pip"}},"template":{"spec":{"containers":[{"image":"localhost:32000/pip-sample:0.2"}]}}},"status":{"observedGeneration":0,"updatedReplicas":0,"readyReplicas":0,"availableReplicas":0}}
	]}`
	pods := `{"items":[{"status":{"phase":"Pending"}}]}`
	script := `#!/bin/sh
printf '%s\n' "microk8s $*" >> "$UCN_COMMAND_LOG"
case "$*" in
  "kubectl get deployments,services "*)
    printf '%s\n' "$UCN_TEST_RESOURCES"
    ;;
  "kubectl get pods --namespace backend "*)
    printf '%s\n' "$UCN_TEST_PODS"
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "test-bin", "microk8s"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UCN_TEST_RESOURCES", resources)
	t.Setenv("UCN_TEST_PODS", pods)

	output, err := captureStdout(t, StatusAll)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 3 {
		t.Fatalf("status output has %d lines, want 3:\n%s", len(lines), output)
	}
	want := []string{
		"NAMESPACE APP NAME VERSION IP ADDRESS PORT STATUS",
		"backend pip-sample 0.2 10.0.0.2 9090 Pending",
		"default go-sample 0.1 10.0.0.1 8080 active",
	}
	for i, line := range lines {
		if got := strings.Join(strings.Fields(line), " "); got != want[i] {
			t.Errorf("line %d = %q, want %q", i, got, want[i])
		}
	}
	wantLog := "microk8s kubectl get deployments,services --all-namespaces -l app.kubernetes.io/managed-by=ucn -o json\n" +
		"microk8s kubectl get pods --namespace backend -l app=pip -o json\n"
	if got := readTestFile(t, logPath); got != wantLog {
		t.Fatalf("status commands =\n%s\nwant:\n%s", got, wantLog)
	}
}
