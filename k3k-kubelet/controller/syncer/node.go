package syncer

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

const (
	nodeControllerName = "node-syncer"
)

// NodeSyncer syncs back certain changes from Virtual cluster to Host cluster when mirroring is enabled
type NodeSyncer struct {
	// Context contains all client information for host and virtual cluster
	*Context
	NodeName string
}

// AddNodeSyncer adds node syncer controller to the manager of the virtual cluster
func AddNodeSyncer(ctx context.Context, virtMgr, hostMgr manager.Manager, clusterName, clusterNamespace, nodeName string) error {
	reconciler := NodeSyncer{
		Context: &Context{
			VirtualClient:    virtMgr.GetClient(),
			HostClient:       hostMgr.GetClient(),
			ClusterName:      clusterName,
			ClusterNamespace: clusterNamespace,
		},
		NodeName: nodeName,
	}

	name := reconciler.Translator.TranslateName(clusterNamespace, nodeControllerName)

	return ctrl.NewControllerManagedBy(virtMgr).
		Named(name).
		For(&corev1.Node{}).WithEventFilter(predicate.NewPredicateFuncs(reconciler.filterResources)).
		Complete(&reconciler)
}

func (c *NodeSyncer) filterResources(object client.Object) bool {
	var cluster v1beta1.Cluster

	ctx := context.Background()

	log := ctrl.LoggerFrom(ctx).WithValues("cluster", c.ClusterName, "clusterNamespace", c.ClusterNamespace)
	ctx = ctrl.LoggerInto(ctx, log)

	if err := c.HostClient.Get(ctx, types.NamespacedName{Name: c.ClusterName, Namespace: c.ClusterNamespace}, &cluster); err != nil {
		return false
	}

	if !cluster.Spec.MirrorHostNodes {
		return false
	}

	log.Info("filtering", "nodename", c.NodeName, "object name", object.GetName())

	// only handle the node you are mirroring to avoid contention
	return c.NodeName == object.GetName()
}

// Reconcile implements reconcile.Reconciler and synchronizes the objects in objs to the host cluster
func (c *NodeSyncer) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	log := ctrl.LoggerFrom(ctx).WithValues("cluster", c.ClusterName, "clusterNamespace", c.ClusterNamespace)
	ctx = ctrl.LoggerInto(ctx, log)

	log.Info("Patching node", "Node", req.Name)

	var cluster v1beta1.Cluster

	if err := c.HostClient.Get(ctx, types.NamespacedName{Name: c.ClusterName, Namespace: c.ClusterNamespace}, &cluster); err != nil {
		return reconcile.Result{}, err
	}

	var virtualNode corev1.Node

	if err := c.VirtualClient.Get(ctx, req.NamespacedName, &virtualNode); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	// get the corresponding host node

	var hostNode corev1.Node
	if err := c.HostClient.Get(ctx, req.NamespacedName, &hostNode); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	patchedNode := hostNode.DeepCopy()

	patchedNode.Labels = virtualNode.Labels
	patchedNode.Annotations = virtualNode.Annotations
	patchedNode.Status.Capacity = virtualNode.Status.Capacity
	patchedNode.Status.Allocatable = virtualNode.Status.Allocatable

	patch := client.MergeFrom(&hostNode)

	data, err := patch.Data(patchedNode)

	log.Info("Patching node data", "data", string(data))
	if err != nil {
		return reconcile.Result{}, err
	}

	if string(data) == "{}" {
		return reconcile.Result{}, nil
	}

	log.Info("Patching node", "Node", patchedNode.Name, "data", string(data))

	return reconcile.Result{}, c.HostClient.Status().Patch(ctx, patchedNode, patch)
}
