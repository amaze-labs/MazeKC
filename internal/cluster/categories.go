// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

// Categories group kinds on the overview and in the kinds list.
const (
	CategoryWorkloads = "workloads"
	CategoryNetwork   = "network"
	CategoryConfig    = "config"
	CategoryStorage   = "storage"
	CategoryCluster   = "cluster"
	CategoryCustom    = "custom"
)

// builtinGroups are the API groups that ship with Kubernetes (or with its
// common SIG add-ons). Any other group is a CRD or an aggregated API: custom.
var builtinGroups = map[string]bool{
	"":                             true,
	"apps":                         true,
	"batch":                        true,
	"autoscaling":                  true,
	"policy":                       true,
	"networking.k8s.io":            true,
	"rbac.authorization.k8s.io":    true,
	"storage.k8s.io":               true,
	"scheduling.k8s.io":            true,
	"coordination.k8s.io":          true,
	"node.k8s.io":                  true,
	"admissionregistration.k8s.io": true,
	"apiextensions.k8s.io":         true,
	"apiregistration.k8s.io":       true,
	"discovery.k8s.io":             true,
	"certificates.k8s.io":          true,
	"flowcontrol.apiserver.k8s.io": true,
	"resource.k8s.io":              true,
	"gateway.networking.k8s.io":    true,
	"snapshot.storage.k8s.io":      true,
	"metrics.k8s.io":               true,
	"events.k8s.io":                true,
}

// builtinCategory maps the resource names of built-in groups to a category.
// Built-in resources not listed here fall into CategoryCluster.
var builtinCategory = map[string]string{
	"pods": CategoryWorkloads, "deployments": CategoryWorkloads, "statefulsets": CategoryWorkloads,
	"daemonsets": CategoryWorkloads, "replicasets": CategoryWorkloads, "jobs": CategoryWorkloads,
	"cronjobs": CategoryWorkloads, "horizontalpodautoscalers": CategoryWorkloads,
	"poddisruptionbudgets": CategoryWorkloads,

	"services": CategoryNetwork, "endpoints": CategoryNetwork, "endpointslices": CategoryNetwork,
	"ingresses": CategoryNetwork, "ingressclasses": CategoryNetwork, "networkpolicies": CategoryNetwork,

	"configmaps": CategoryConfig, "secrets": CategoryConfig, "resourcequotas": CategoryConfig,
	"limitranges": CategoryConfig,

	"persistentvolumeclaims": CategoryStorage, "persistentvolumes": CategoryStorage,
	"storageclasses": CategoryStorage, "volumeattachments": CategoryStorage, "csidrivers": CategoryStorage,
	"csinodes": CategoryStorage, "csistoragecapacities": CategoryStorage,
}

// categoryOf returns the category of a resource in a group.
func categoryOf(group, resource string) string {
	switch group {
	case "gateway.networking.k8s.io":
		return CategoryNetwork
	case "snapshot.storage.k8s.io":
		return CategoryStorage
	}
	if !builtinGroups[group] {
		return CategoryCustom
	}
	if c, ok := builtinCategory[resource]; ok {
		return c
	}
	return CategoryCluster
}

// excluded reports whether a resource never appears in the kinds list:
// events have their own screen, metrics are polled, componentstatuses are
// deprecated and bindings are write-only.
func excluded(group, resource string) bool {
	switch {
	case resource == "events" && (group == "" || group == "events.k8s.io"):
		return true
	case group == "metrics.k8s.io":
		return true
	case group == "" && (resource == "componentstatuses" || resource == "bindings"):
		return true
	}
	return false
}
