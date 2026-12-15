package deployer

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"text/tabwriter"
)

const (
	managedByLabel = "app.kubernetes.io/managed-by"
	nameLabel      = "app.kubernetes.io/name"
	versionLabel   = "app.kubernetes.io/version"
)

type allStatus struct {
	namespace  string
	name       string
	version    string
	ipAddress  string
	ports      string
	state      string
	deployment *kubeResource
	service    *kubeResource
}

// StatusAll displays all currently deployed UCN applications in MicroK8s.
func StatusAll() error {
	output, err := kubectlOutput(
		"get", "deployments,services", "--all-namespaces",
		"-l", managedByLabel+"=ucn", "-o", "json",
	)
	if err != nil {
		return err
	}
	var resources resourceList
	if err := json.Unmarshal(output, &resources); err != nil {
		return fmt.Errorf("decoding kubectl resources: %w", err)
	}

	applications := map[string]*allStatus{}
	for i := range resources.Items {
		resource := &resources.Items[i]
		name := resource.Metadata.Labels[nameLabel]
		if name == "" {
			name = resource.Metadata.Name
		}
		namespace := resource.Metadata.Namespace
		if namespace == "" {
			namespace = "default"
		}
		key := namespace + "/" + name
		application, ok := applications[key]
		if !ok {
			application = &allStatus{namespace: namespace, name: name}
			applications[key] = application
		}
		if version := resource.Metadata.Labels[versionLabel]; version != "" {
			application.version = version
		}
		switch resource.Kind {
		case "Deployment":
			application.deployment = resource
		case "Service":
			application.service = resource
		}
	}

	keys := make([]string, 0, len(applications))
	for key := range applications {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]allStatus, 0, len(keys))
	for _, key := range keys {
		application := applications[key]
		application.ipAddress, application.ports = serviceEndpoint(application.service)
		application.state = "NotFound"
		if application.deployment != nil {
			application.state = "active"
			if !deploymentActive(application.deployment) {
				application.state, err = nonActiveState(application.deployment)
				if err != nil {
					return err
				}
			}
			if application.version == "" {
				containers := application.deployment.Spec.Template.Spec.Containers
				if len(containers) > 0 {
					application.version = imageVersion(containers[0].Image)
				}
			}
		}
		if application.version == "" {
			application.version = "<unknown>"
		}
		rows = append(rows, *application)
	}

	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NAMESPACE\tAPP NAME\tVERSION\tIP ADDRESS\tPORT\tSTATUS")
	for _, application := range rows {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n",
			application.namespace, application.name, application.version,
			application.ipAddress, application.ports, application.state)
	}
	return table.Flush()
}
