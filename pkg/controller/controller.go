// Package controller holds the helpers shared by the k3k controllers, such as k3s
// image and version resolution and length-safe name generation.
package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

const (
	namePrefix = "k3k"
	// AdminCommonName is the common name of the admin certificate of a virtual cluster.
	AdminCommonName = "system:admin"
)

// Backoff is the cluster creation duration backoff
var Backoff = wait.Backoff{
	Steps:    5,
	Duration: 5 * time.Second,
	Factor:   2,
	Jitter:   0.1,
}

// K3sVersion encapsulates the resolved version metadata for a child K3s cluster.
type K3sVersion struct {
	// Raw holds the resolved version string (e.g. "v1.31.1-k3s1" or "latest").
	Raw string
}

// ResolveK3sVersion extracts and resolves the target K3s version from the Cluster CR.
// It prioritizes cluster.Spec.Version, falls back to cluster.Status.HostVersion with
// a default "-k3s1" release suffix, and defaults to "latest" if neither is populated.
func ResolveK3sVersion(cluster *v1beta1.Cluster) K3sVersion {
	if cluster.Spec.Version != "" {
		return K3sVersion{Raw: cluster.Spec.Version}
	}

	if cluster.Status.HostVersion != "" {
		return K3sVersion{Raw: cluster.Status.HostVersion + "-k3s1"}
	}

	return K3sVersion{Raw: "latest"}
}

// ImageTag returns the version string formatted for container image references
// (e.g., v1.31.1-k3s1).
func (v K3sVersion) ImageTag() string {
	return v.Raw
}

// ReleaseName returns the version string formatted for GitHub releases, replacing the last '-'
// with the '+' delimiter (e.g., "v1.31.1+k3s1" or "v1.31.1-rc1+k3s1").
func (v K3sVersion) ReleaseName() string {
	i := strings.LastIndex(v.Raw, "-")
	if i < 0 {
		return v.Raw
	}

	return v.Raw[:i] + "+" + v.Raw[i+1:]
}

// KubernetesVersion extracts the base semver string by stripping both build ('+') and prerelease/k3s ('-') metadata tags
// (e.g., "v1.31.1").
func (v K3sVersion) KubernetesVersion() string {
	return strings.Split(strings.Split(v.Raw, "-")[0], "+")[0]
}

// K3SImage returns the rancher/k3s image tagged with the found K3SVersion.
func K3SImage(cluster *v1beta1.Cluster, k3SImage string) string {
	k3sVersion := ResolveK3sVersion(cluster)
	return k3SImage + ":" + k3sVersion.ImageTag()
}

// AppliedSync returns the sync config enforced by the cluster's policy, if any, or the cluster's own.
func AppliedSync(cluster *v1beta1.Cluster) *v1beta1.SyncConfig {
	if cluster.Status.Policy != nil && cluster.Status.Policy.Sync != nil {
		return cluster.Status.Policy.Sync
	}

	return cluster.Spec.Sync
}

// PriorityClassName returns the priority class of the cluster pods: the one from the
// policy status if set and not empty, otherwise the one from the spec.
func PriorityClassName(cluster *v1beta1.Cluster) string {
	priorityClassName := cluster.Spec.PriorityClass
	if cluster.Status.Policy != nil && cluster.Status.Policy.PriorityClass != nil && *cluster.Status.Policy.PriorityClass != "" {
		priorityClassName = *cluster.Status.Policy.PriorityClass
	}

	return priorityClassName
}

// FilterDNSNames returns only the DNS names of the given list, dropping the IP addresses.
// It is useful for the fields that cannot hold an IP, like the hosts of an Ingress.
func FilterDNSNames(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return net.ParseIP(name) != nil
	})
}

// SafeConcatNameWithPrefix runs the SafeConcatName with extra prefix.
func SafeConcatNameWithPrefix(name ...string) string {
	return SafeConcatName(append([]string{namePrefix}, name...)...)
}

// SafeConcatName concatenates the given strings and ensures the returned name is under 64 characters
// by cutting the string off at 57 characters and setting the last 6 with an encoded version of the concatenated string.
// Empty strings in the array will be ignored.
func SafeConcatName(name ...string) string {
	name = slices.DeleteFunc(name, func(s string) bool {
		return s == ""
	})

	fullPath := strings.Join(name, "-")
	if len(fullPath) < 64 {
		return fullPath
	}

	digest := sha256.Sum256([]byte(fullPath))

	// since we cut the string in the middle, the last char may not be compatible with what is expected in k8s
	// we are checking and if necessary removing the last char
	c := fullPath[56]
	if 'a' <= c && c <= 'z' || '0' <= c && c <= '9' {
		return fullPath[0:57] + "-" + hex.EncodeToString(digest[0:])[0:5]
	}

	return fullPath[0:56] + "-" + hex.EncodeToString(digest[0:])[0:6]
}

// FilterResources determines whether a given Kubernetes object should be included based on the provided
// enabled flag, equality based Selector and set based LabelSelector
//
// It returns true if the object matches the criteria or if the selector is empty, and false otherwise.
// If the resource is not enabled, it only returns true if the object has a deletion timestamp.
// Errors from parsed selectors are logged and ignored
func FilterResources(ctx context.Context, object client.Object, enabled bool, selector map[string]string, labelSelector *metav1.LabelSelector) bool {
	log := ctrl.LoggerFrom(ctx)
	// If syncing is disabled, only process deletions to allow for cleanup.
	if !enabled {
		return object.GetDeletionTimestamp() != nil
	}

	parsedSelector, err := buildSelector(selector, labelSelector)
	if err != nil {
		log.V(1).Info("failed to parse selector", "error", err)
		return object.GetDeletionTimestamp() != nil
	}

	return parsedSelector.Matches(labels.Set(object.GetLabels()))
}

// FilterResourcesWithFinalizer is FilterResources for the objects of the virtual cluster that are synced to the host,
// where the syncer adds the given finalizer to the object.
//
// A terminating object is only accepted if it has the finalizer, as it was synced before and needs to be cleaned up,
// even if it doesn't match the selector anymore or the sync was disabled. A terminating object without the finalizer
// was never synced, so there is nothing to clean up. The other objects are filtered with FilterResources.
func FilterResourcesWithFinalizer(ctx context.Context, object client.Object, finalizer string, enabled bool, selector map[string]string, labelSelector *metav1.LabelSelector) bool {
	if object.GetDeletionTimestamp() != nil {
		return controllerutil.ContainsFinalizer(object, finalizer)
	}

	return FilterResources(ctx, object, enabled, selector, labelSelector)
}

// buildSelector returns the parsed selector matching the resources to sync, combining the equality-based
// set with the set-based label selector. A resource must match both to be selected.
func buildSelector(set map[string]string, labelSelector *metav1.LabelSelector) (labels.Selector, error) {
	selector := labels.SelectorFromSet(set)

	if labelSelector == nil {
		return selector, nil
	}

	setBased, err := metav1.LabelSelectorAsSelector(labelSelector)
	if err != nil {
		return nil, err
	}

	requirements, _ := setBased.Requirements()

	return selector.Add(requirements...), nil
}
