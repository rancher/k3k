// Package syncer mirrors the resources a virtual cluster's pods depend on -
// configmaps, secrets, services, ingresses, persistent volume claims, priority
// classes and events - between the virtual cluster and the host cluster.
package syncer

import (
	"context"
	"fmt"
	"reflect"

	"sigs.k8s.io/controller-runtime/pkg/client"

	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/rancher/k3k/k3k-kubelet/translate"
)

// Context holds the clients and the translator the syncers use to move resources
// between the virtual and the host cluster.
type Context struct {
	ClusterName      string
	ClusterNamespace string
	VirtualClient    client.Client
	HostClient       client.Client
	Translator       translate.ToHostTranslator
}

// syncedHostCopy returns the host copy of a virtual object, the synced object being the translation of
// the virtual one that gives the name of the copy. It returns nil if there is no copy, or if the host object
// with that name was not synced from the virtual one.
//
// The finalizers and the labels of the virtual object can be written by its users, so they can't tell if
// it was ever synced, and the host object with that name could be an unrelated one. The markers added to
// the host objects when syncing them can't be written by the users of the virtual cluster.
func (c *Context) syncedHostCopy(ctx context.Context, virtual, synced client.Object) (client.Object, error) {
	current, ok := reflect.New(reflect.TypeOf(synced).Elem()).Interface().(client.Object)
	if !ok {
		return nil, fmt.Errorf("unsupported host object type %T", synced)
	}

	if err := c.HostClient.Get(ctx, client.ObjectKeyFromObject(synced), current); err != nil {
		return nil, client.IgnoreNotFound(err)
	}

	if !c.Translator.IsSyncedFrom(current, virtual) {
		ctrl.LoggerFrom(ctx).Info("ignoring the host object, it was not synced from the virtual one",
			"kind", fmt.Sprintf("%T", current), "name", current.GetName(), "namespace", current.GetNamespace())

		return nil, nil
	}

	return current, nil
}

// deleteHostCopy deletes the host copy of a virtual object, if there is one. See syncedHostCopy.
func (c *Context) deleteHostCopy(ctx context.Context, virtual, synced client.Object) error {
	current, err := c.syncedHostCopy(ctx, virtual, synced)
	if err != nil || current == nil {
		return err
	}

	return deleteChecked(ctx, c.HostClient, current)
}

// deleteChecked deletes an object that was read before, but only if it is still the same object: if it was
// deleted and created again in the meantime, the new one was not checked and the delete fails with a conflict,
// so that it is retried.
func deleteChecked(ctx context.Context, c client.Client, object client.Object) error {
	var options []client.DeleteOption

	// the UID is always set by the API server, but not by the fake clients of the tests
	if uid := object.GetUID(); uid != "" {
		options = append(options, client.Preconditions{UID: &uid})
	}

	return client.IgnoreNotFound(c.Delete(ctx, object, options...))
}
