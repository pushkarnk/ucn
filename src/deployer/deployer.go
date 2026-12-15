package deployer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"text/template"
	"time"

	"github.com/pushkarnk/ucn/src/imager"
	"github.com/pushkarnk/ucn/src/util"
	"gopkg.in/yaml.v3"
)

const (
	localRegistryEndpoint   = "http://localhost:32000"
	localRegistryRepository = "localhost:32000"
	kustomizeDirectory      = ".ucn/build/kustomize"
)

const baseKustomization = `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - deployment.yaml
  - service.yaml
`

const overlayKustomization = `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: default
resources:
  - base
labels:
  - includeSelectors: false
    includeTemplates: false
    pairs:
      app.kubernetes.io/managed-by: ucn
      app.kubernetes.io/name: {{.Name}}
      app.kubernetes.io/version: {{printf "%q" .Version}}
images:
  - name: {{.Name}}
    newName: {{.Repository}}
    newTag: {{printf "%q" .Version}}
`

const deploymentDescriptor = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{.Name}}
  labels:
    app.kubernetes.io/name: {{.Name}}
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: {{.Name}}
  template:
    metadata:
      labels:
        app.kubernetes.io/name: {{.Name}}
    spec:
      containers:
        - name: {{.Name}}
          image: {{.Name}}:{{.Version}}
          imagePullPolicy: IfNotPresent
          ports:
            - name: http
              containerPort: {{.Port}}
`

const serviceDescriptor = `apiVersion: v1
kind: Service
metadata:
  name: {{.Name}}
  labels:
    app.kubernetes.io/name: {{.Name}}
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: {{.Name}}
  ports:
    - name: http
      port: {{.Port}}
      targetPort: http
`

type templateValues struct {
	Name       string
	Version    string
	Repository string
	Port       int
}

// Deploy builds and publishes the production image, then submits its descriptors
// to MicroK8s without waiting for the rollout to complete.
func Deploy(path string, config util.UcnConfig, descriptors string) error {
	return deployAtRegistry(path, config, descriptors, localRegistryEndpoint, localRegistryRepository)
}

func deployAtRegistry(path string, config util.UcnConfig, descriptors, registryEndpoint, registryRepository string) error {
	if err := checkRegistry(registryEndpoint); err != nil {
		return err
	}
	if err := imager.CreateDeployImage(path, config, false); err != nil {
		return err
	}
	rock, err := util.CheckForRock(path, config.Name+"_"+config.Version)
	if err != nil {
		return err
	}
	if rock == "" {
		return fmt.Errorf("no production rock found for %s:%s", config.Name, config.Version)
	}

	repository := registryRepository + "/" + config.Name
	image := repository + ":" + config.Version
	util.Logf("info", "deployer", "Pushing %s", image)
	if err := util.RunShellCommandStreamed([]string{
		"skopeo", "--insecure-policy", "copy", "--dest-tls-verify=false",
		"oci-archive:" + filepath.Join(path, rock),
		"docker://" + image,
	}, 0); err != nil {
		return err
	}

	if err := prepareKustomization(path, config, repository, descriptors); err != nil {
		return err
	}
	directory := filepath.Join(path, kustomizeDirectory)
	util.Logf("info", "deployer", "Submitting Kustomize descriptors to MicroK8s")
	if err := util.RunShellCommandStreamed([]string{"microk8s", "kubectl", "apply", "-k", directory}, 0); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Deployment submitted; run `ucn deploy status` to check its status")
	return nil
}

type resourceList struct {
	Items []kubeResource `json:"items"`
}

type kubeResource struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name       string            `json:"name"`
		Namespace  string            `json:"namespace"`
		Generation int64             `json:"generation"`
		Labels     map[string]string `json:"labels"`
	} `json:"metadata"`
	Spec struct {
		ClusterIP string `json:"clusterIP"`
		Ports     []struct {
			Port int `json:"port"`
		} `json:"ports"`
		Replicas *int32 `json:"replicas"`
		Selector struct {
			MatchLabels map[string]string `json:"matchLabels"`
		} `json:"selector"`
		Template struct {
			Spec struct {
				Containers []struct {
					Image string `json:"image"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration int64 `json:"observedGeneration"`
		ReadyReplicas      int32 `json:"readyReplicas"`
		AvailableReplicas  int32 `json:"availableReplicas"`
		UpdatedReplicas    int32 `json:"updatedReplicas"`
		Conditions         []struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"conditions"`
	} `json:"status"`
}

type kubePod struct {
	Metadata struct {
		DeletionTimestamp string `json:"deletionTimestamp"`
	} `json:"metadata"`
	Status struct {
		Phase             string `json:"phase"`
		ContainerStatuses []struct {
			State struct {
				Waiting *struct {
					Reason string `json:"reason"`
				} `json:"waiting"`
				Terminated *struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

type podList struct {
	Items []kubePod `json:"items"`
}

// Status displays the application image, endpoint, and rollout state.
func Status(path string) error {
	directory, err := lastDeploymentDirectory(path)
	if err != nil {
		return err
	}
	name, version, err := lastDeploymentIdentity(directory)
	if err != nil {
		return err
	}
	output, err := kubectlOutput("get", "-k", directory, "-o", "json")
	if err != nil {
		if strings.Contains(err.Error(), "(NotFound)") {
			return printStatus(name, version, "<none>", "<none>", "NotFound")
		}
		return err
	}
	var resources resourceList
	if err := json.Unmarshal(output, &resources); err != nil {
		return fmt.Errorf("decoding kubectl resources: %w", err)
	}

	var deployment, service *kubeResource
	for i := range resources.Items {
		resource := &resources.Items[i]
		switch resource.Kind {
		case "Deployment":
			if deployment == nil {
				deployment = resource
			}
		case "Service":
			if service == nil {
				service = resource
			}
		}
	}
	if deployment == nil {
		return errors.New("no Deployment found in the deployed resources")
	}

	name = deployment.Metadata.Name
	version = "<unknown>"
	if containers := deployment.Spec.Template.Spec.Containers; len(containers) > 0 {
		version = imageVersion(containers[0].Image)
	}
	ipAddress, ports := serviceEndpoint(service)

	state := "active"
	if !deploymentActive(deployment) {
		state, err = nonActiveState(deployment)
		if err != nil {
			return err
		}
	}
	return printStatus(name, version, ipAddress, ports, state)
}

func lastDeploymentIdentity(directory string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(directory, "kustomization.yaml"))
	if err != nil {
		return "", "", err
	}
	var overlay struct {
		Images []struct {
			Name   string `yaml:"name"`
			NewTag string `yaml:"newTag"`
		} `yaml:"images"`
	}
	if err := yaml.Unmarshal(data, &overlay); err != nil {
		return "", "", fmt.Errorf("decoding generated kustomization: %w", err)
	}
	if len(overlay.Images) == 0 || overlay.Images[0].Name == "" {
		return "", "", errors.New("generated kustomization has no application image")
	}
	version := overlay.Images[0].NewTag
	if version == "" {
		version = "latest"
	}
	return overlay.Images[0].Name, version, nil
}

func printStatus(name, version, ipAddress, ports, state string) error {
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "APP NAME\tVERSION\tIP ADDRESS\tPORT\tSTATUS")
	fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", name, version, ipAddress, ports, state)
	return table.Flush()
}

func serviceEndpoint(service *kubeResource) (string, string) {
	ipAddress, ports := "<none>", "<none>"
	if service == nil {
		return ipAddress, ports
	}
	if service.Spec.ClusterIP != "" {
		ipAddress = service.Spec.ClusterIP
	}
	if len(service.Spec.Ports) > 0 {
		values := make([]string, len(service.Spec.Ports))
		for i, port := range service.Spec.Ports {
			values[i] = strconv.Itoa(port.Port)
		}
		ports = strings.Join(values, ",")
	}
	return ipAddress, ports
}

func deploymentActive(deployment *kubeResource) bool {
	desired := int32(1)
	if deployment.Spec.Replicas != nil {
		desired = *deployment.Spec.Replicas
	}
	return desired > 0 &&
		deployment.Status.ObservedGeneration >= deployment.Metadata.Generation &&
		deployment.Status.UpdatedReplicas == desired &&
		deployment.Status.ReadyReplicas == desired &&
		deployment.Status.AvailableReplicas == desired
}

func nonActiveState(deployment *kubeResource) (string, error) {
	selector := labelSelector(deployment.Spec.Selector.MatchLabels)
	if selector != "" {
		args := []string{"get", "pods"}
		if deployment.Metadata.Namespace != "" {
			args = append(args, "--namespace", deployment.Metadata.Namespace)
		}
		args = append(args, "-l", selector, "-o", "json")
		output, err := kubectlOutput(args...)
		if err != nil {
			return "", err
		}
		var pods podList
		if err := json.Unmarshal(output, &pods); err != nil {
			return "", fmt.Errorf("decoding kubectl pods: %w", err)
		}
		state := ""
		for _, pod := range pods.Items {
			state = kubectlPodState(pod)
			if state != "Running" {
				return state, nil
			}
		}
		if state != "" {
			return state, nil
		}
	}
	for _, condition := range deployment.Status.Conditions {
		if condition.Status == "False" && condition.Reason != "" {
			return condition.Reason, nil
		}
	}
	return "Pending", nil
}

func kubectlPodState(pod kubePod) string {
	if pod.Metadata.DeletionTimestamp != "" {
		return "Terminating"
	}
	for _, container := range pod.Status.ContainerStatuses {
		if waiting := container.State.Waiting; waiting != nil && waiting.Reason != "" {
			return waiting.Reason
		}
		if terminated := container.State.Terminated; terminated != nil && terminated.Reason != "" {
			return terminated.Reason
		}
	}
	if pod.Status.Phase == "" {
		return "Unknown"
	}
	return pod.Status.Phase
}

func labelSelector(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = key + "=" + labels[key]
	}
	return strings.Join(parts, ",")
}

func imageVersion(image string) string {
	if at := strings.LastIndex(image, "@"); at >= 0 && at+1 < len(image) {
		return image[at+1:]
	}
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		return image[colon+1:]
	}
	return "latest"
}

func kubectlOutput(args ...string) ([]byte, error) {
	commandArgs := append([]string{"kubectl"}, args...)
	command := exec.Command("microk8s", commandArgs...)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return nil, fmt.Errorf("microk8s %s: %s: %w", strings.Join(commandArgs, " "), message, err)
		}
		return nil, fmt.Errorf("microk8s %s: %w", strings.Join(commandArgs, " "), err)
	}
	return output, nil
}

// Stop deletes the resources from the last deployment.
func Stop(path string) error {
	directory, err := lastDeploymentDirectory(path)
	if err != nil {
		return err
	}
	return util.RunShellCommandStreamed([]string{"microk8s", "kubectl", "delete", "-k", directory}, 0)
}

func lastDeploymentDirectory(path string) (string, error) {
	directory := filepath.Join(path, kustomizeDirectory)
	if info, err := os.Stat(filepath.Join(directory, "kustomization.yaml")); err != nil || !info.Mode().IsRegular() {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return "", errors.New("no generated deployment found; run `ucn deploy --target=microk8s --deployment=kustomize` first")
	}
	return directory, nil
}

func checkRegistry(endpoint string) error {
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(strings.TrimRight(endpoint, "/") + "/v2/")
	if err != nil {
		return fmt.Errorf("local registry is unavailable at %s: %w; enable it with `microk8s enable registry`", endpoint, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("local registry at %s returned %s; enable it with `microk8s enable registry`", endpoint, response.Status)
	}
	return nil
}

func prepareKustomization(path string, config util.UcnConfig, repository, descriptors string) error {
	values := templateValues{
		Name:       config.Name,
		Version:    config.Version,
		Repository: repository,
	}
	root := filepath.Join(path, kustomizeDirectory)
	base := filepath.Join(root, "base")
	source := ""

	if descriptors == "" {
		if config.Deployment == nil || config.Deployment.Kustomize == nil || config.Deployment.Kustomize.Port == 0 {
			return errors.New("deployment.kustomize.port is required when --descriptors is not provided")
		}
		values.Port = config.Deployment.Kustomize.Port
		if values.Port < 1 || values.Port > 65535 {
			return fmt.Errorf("deployment.kustomize.port must be between 1 and 65535, got %d", values.Port)
		}
	} else {
		source = descriptors
		if !filepath.IsAbs(source) {
			source = filepath.Join(path, source)
		}
		info, err := os.Stat(source)
		if err != nil {
			return fmt.Errorf("reading deployment descriptors: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("deployment descriptors path %q is not a directory", descriptors)
		}
		if info, err := os.Stat(filepath.Join(source, "kustomization.yaml")); err != nil || !info.Mode().IsRegular() {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return fmt.Errorf("deployment descriptors directory %q has no kustomization.yaml", descriptors)
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		sourceAbs, err := filepath.Abs(source)
		if err != nil {
			return err
		}
		if pathWithin(rootAbs, sourceAbs) || pathWithin(sourceAbs, rootAbs) {
			return errors.New("deployment descriptors and the generated kustomize directory must not contain each other")
		}
	}

	if err := os.RemoveAll(root); err != nil {
		return err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	if source != "" {
		if err := os.CopyFS(base, os.DirFS(source)); err != nil {
			return fmt.Errorf("copying deployment descriptors: %w", err)
		}
	} else {
		if err := writeTemplate(filepath.Join(base, "deployment.yaml"), deploymentDescriptor, values); err != nil {
			return err
		}
		if err := writeTemplate(filepath.Join(base, "service.yaml"), serviceDescriptor, values); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(base, "kustomization.yaml"), []byte(baseKustomization), 0o644); err != nil {
			return err
		}
	}
	return writeTemplate(filepath.Join(root, "kustomization.yaml"), overlayKustomization, values)
}

func pathWithin(parent, child string) bool {
	return child == parent || strings.HasPrefix(child, parent+string(os.PathSeparator))
}

func writeTemplate(path, text string, values templateValues) error {
	tmpl, err := template.New(filepath.Base(path)).Option("missingkey=error").Parse(text)
	if err != nil {
		return err
	}
	var output bytes.Buffer
	if err := tmpl.Execute(&output, values); err != nil {
		return err
	}
	return os.WriteFile(path, output.Bytes(), 0o644)
}
