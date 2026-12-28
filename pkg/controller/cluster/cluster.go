// Package cluster reconciles Cluster objects into the host cluster resources that
// run a virtual cluster's servers and agents.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/events"
	"k8s.io/client-go/util/workqueue"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlcontroller "sigs.k8s.io/controller-runtime/pkg/controller"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/cluster/agent"
	"github.com/rancher/k3k/pkg/controller/cluster/server"
	"github.com/rancher/k3k/pkg/controller/cluster/server/bootstrap"
	"github.com/rancher/k3k/pkg/controller/kubeconfig"
	"github.com/rancher/k3k/pkg/controller/policy"
	"github.com/rancher/k3k/pkg/k3s"
)

const (
	clusterController    = "k3k-cluster-controller"
	clusterFinalizerName = "cluster.k3k.io/finalizer"
	// ClusterInvalidName is the namespace name that a cluster may not be created in.
	ClusterInvalidName = "system"

	// SyncEnabledLabelKey marks a resource as synced between the host and virtual cluster.
	SyncEnabledLabelKey = "k3k.io/sync-enabled"
	// SyncSourceLabelKey records which side a synced resource originated from.
	SyncSourceLabelKey = "k3k.io/sync-source"
	// SyncSourceHostLabel is the SyncSourceLabelKey value for host cluster resources.
	SyncSourceHostLabel = "host"

	// ProviderLabelKey is the label marking which provider manages a resource.
	ProviderLabelKey = "provider.cattle.io"
	// ProviderLabelValue is the ProviderLabelKey value for the resources k3k manages.
	ProviderLabelValue = "k3k"

	defaultVirtualClusterCIDR = "10.52.0.0/16"
	defaultVirtualServiceCIDR = "10.53.0.0/16"
	defaultSharedClusterCIDR  = "10.42.0.0/16"
	defaultSharedServiceCIDR  = "10.43.0.0/16"
	memberRemovalTimeout      = time.Minute * 1

	storageClassEnabledIndexField       = "spec.sync.storageClasses.enabled"
	storageClassStatusEnabledIndexField = "status.policy.sync.storageClasses.enabled"

	etcdRestoreFinalizerName = "etcdrestore.k3k.io/finalizer"
)

var (
	// ErrClusterValidation is returned when a Cluster spec fails validation.
	ErrClusterValidation = errors.New("cluster validation error")
	// ErrCustomCACertSecretMissing is returned when a cluster names a custom CA secret
	// that does not exist.
	ErrCustomCACertSecretMissing = errors.New("custom CA certificate secret is missing")
)

// Config holds the images and pull settings the reconciler uses for the servers and
// agents it creates.
type Config struct {
	ClusterCIDR                 string
	SharedAgentImage            string
	SharedAgentImagePullPolicy  string
	VirtualAgentImage           string
	VirtualAgentImagePullPolicy string
	K3SServerImage              string
	K3SServerImagePullPolicy    string
	ServerImagePullSecrets      []string
	AgentImagePullSecrets       []string
}

// Reconciler reconciles Cluster objects into the server and agent workloads that
// back a virtual cluster.
type Reconciler struct {
	DiscoveryClient *discovery.DiscoveryClient
	Client          client.Client
	RestCfg         *rest.Config
	PortAllocator   *agent.PortAllocator

	events.EventRecorder
	Config
}

// Add adds a new controller to the manager
func Add(ctx context.Context, mgr manager.Manager, config *Config, maxConcurrentReconciles int, portAllocator *agent.PortAllocator) error {
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(mgr.GetConfig())
	if err != nil {
		return err
	}

	if config.SharedAgentImage == "" {
		return errors.New("missing shared agent image")
	}

	// initialize a new Reconciler
	reconciler := Reconciler{
		DiscoveryClient: discoveryClient,
		Client:          mgr.GetClient(),
		RestCfg:         mgr.GetConfig(),
		EventRecorder:   mgr.GetEventRecorder(clusterController),
		PortAllocator:   portAllocator,
		Config:          *config,
	}

	// index the 'spec.sync.storageClasses.enabled' field
	err = mgr.GetCache().IndexField(ctx, &v1beta1.Cluster{}, storageClassEnabledIndexField, func(rawObj client.Object) []string {
		vc, ok := rawObj.(*v1beta1.Cluster)
		if !ok {
			return []string{"false"}
		}

		if vc.Spec.Sync != nil && vc.Spec.Sync.StorageClasses.Enabled {
			return []string{"true"}
		}

		return []string{"false"}
	})
	if err != nil {
		return err
	}

	// index the 'status.policy.sync.storageClasses.enabled' field
	err = mgr.GetCache().IndexField(ctx, &v1beta1.Cluster{}, storageClassStatusEnabledIndexField, func(rawObj client.Object) []string {
		vc, ok := rawObj.(*v1beta1.Cluster)
		if !ok {
			return []string{"false"}
		}

		if vc.Status.Policy != nil && vc.Status.Policy.Sync != nil && vc.Status.Policy.Sync.StorageClasses.Enabled {
			return []string{"true"}
		}

		return []string{"false"}
	})
	if err != nil {
		return err
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&v1beta1.Cluster{}).
		Watches(&corev1.Namespace{}, namespaceEventHandler(&reconciler)).
		Watches(&storagev1.StorageClass{},
			handler.EnqueueRequestsFromMapFunc(reconciler.mapStorageClassToCluster),
		).
		Watches(&v1beta1.EtcdRestore{}, handler.EnqueueRequestsFromMapFunc(reconciler.mapRestoreToCluster)).
		Owns(&appsv1.StatefulSet{}).
		Owns(&corev1.Service{}).
		WithOptions(ctrlcontroller.Options{MaxConcurrentReconciles: maxConcurrentReconciles}).
		Complete(&reconciler)
}

func (c *Reconciler) mapStorageClassToCluster(ctx context.Context, obj client.Object) []reconcile.Request {
	log := ctrl.LoggerFrom(ctx)

	if _, ok := obj.(*storagev1.StorageClass); !ok {
		return nil
	}

	// Merge and deduplicate clusters
	allClusters := make(map[types.NamespacedName]struct{})

	var specClusterList v1beta1.ClusterList
	if err := c.Client.List(ctx, &specClusterList, client.MatchingFields{storageClassEnabledIndexField: "true"}); err != nil {
		log.Error(err, "error listing clusters with spec sync enabled for storageclass sync")
	} else {
		for _, cluster := range specClusterList.Items {
			allClusters[client.ObjectKeyFromObject(&cluster)] = struct{}{}
		}
	}

	var statusClusterList v1beta1.ClusterList
	if err := c.Client.List(ctx, &statusClusterList, client.MatchingFields{storageClassStatusEnabledIndexField: "true"}); err != nil {
		log.Error(err, "error listing clusters with status sync enabled for storageclass sync")
	} else {
		for _, cluster := range statusClusterList.Items {
			allClusters[client.ObjectKeyFromObject(&cluster)] = struct{}{}
		}
	}

	requests := make([]reconcile.Request, 0, len(allClusters))
	for key := range allClusters {
		requests = append(requests, reconcile.Request{NamespacedName: key})
	}

	return requests
}

func (*Reconciler) mapRestoreToCluster(ctx context.Context, obj client.Object) []reconcile.Request {
	restore, ok := obj.(*v1beta1.EtcdRestore)

	if !ok {
		return nil
	}

	if restore.Spec.ClusterRef == nil || restore.Spec.ClusterRef.Name == "" {
		return nil
	}

	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Name:      restore.Spec.ClusterRef.Name,
		Namespace: restore.Namespace,
	}}}
}

func namespaceEventHandler(s *Reconciler) handler.Funcs {
	return handler.Funcs{
		// We don't need to update for create or delete events
		CreateFunc: func(context.Context, event.CreateEvent, workqueue.TypedRateLimitingInterface[reconcile.Request]) {},
		DeleteFunc: func(context.Context, event.DeleteEvent, workqueue.TypedRateLimitingInterface[reconcile.Request]) {},
		// When a Namespace is updated, if it has the "policy.k3k.io/policy-name" label
		UpdateFunc: func(ctx context.Context, e event.UpdateEvent, q workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			oldNs, okOld := e.ObjectOld.(*corev1.Namespace)
			newNs, okNew := e.ObjectNew.(*corev1.Namespace)

			if !okOld || !okNew {
				return
			}

			oldVCPName := oldNs.Labels[policy.PolicyNameLabelKey]
			newVCPName := newNs.Labels[policy.PolicyNameLabelKey]

			// If policy hasn't changed we can skip the reconciliation
			if oldVCPName == newVCPName {
				return
			}

			// Enqueue all the Cluster in the namespace
			var clusterList v1beta1.ClusterList
			if err := s.Client.List(ctx, &clusterList, client.InNamespace(oldNs.Name)); err != nil {
				return
			}

			for _, cluster := range clusterList.Items {
				q.Add(reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&cluster)})
			}
		},
	}
}

// Reconcile provisions the servers and agents of a Cluster and keeps its status up to
// date, or finalizes the cluster when it is being deleted.
func (c *Reconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	log := ctrl.LoggerFrom(ctx)
	log.Info("Reconciling Cluster")

	var cluster v1beta1.Cluster
	if err := c.Client.Get(ctx, req.NamespacedName, &cluster); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	// if DeletionTimestamp is not Zero -> finalize the object
	if !cluster.DeletionTimestamp.IsZero() {
		return c.finalizeCluster(ctx, &cluster)
	}

	// check for restoration requests
	eligibleRestore, err := c.findEligibleRestore(ctx, &cluster)
	if err != nil {
		return reconcile.Result{}, err
	}

	if eligibleRestore != nil {
		return c.restoreCluster(ctx, &cluster, eligibleRestore)
	}

	// Set initial status if not already set
	if cluster.Status.Phase == "" || cluster.Status.Phase == v1beta1.ClusterUnknown {
		log.V(1).Info("Updating Cluster status phase")

		cluster.Status.Phase = v1beta1.ClusterProvisioning
		meta.SetStatusCondition(&cluster.Status.Conditions, metav1.Condition{
			Type:    ConditionReady,
			Status:  metav1.ConditionFalse,
			Reason:  ReasonProvisioning,
			Message: "Cluster is being provisioned",
		})

		if err := c.Client.Status().Update(ctx, &cluster); err != nil {
			return reconcile.Result{}, err
		}

		// the update of the Cluster triggers a new reconciliation
		return reconcile.Result{}, nil
	}

	// add finalizer
	if controllerutil.AddFinalizer(&cluster, clusterFinalizerName) {
		log.V(1).Info("Updating Cluster adding finalizer")

		if err := c.Client.Update(ctx, &cluster); err != nil {
			return reconcile.Result{}, err
		}

		// the update of the Cluster triggers a new reconciliation
		return reconcile.Result{}, nil
	}

	orig := cluster.DeepCopy()

	reconcilerErr := c.reconcileCluster(ctx, &cluster)

	if !equality.Semantic.DeepEqual(orig.Status, cluster.Status) {
		log.Info("Updating Cluster status")

		if err := c.Client.Status().Update(ctx, &cluster); err != nil {
			return reconcile.Result{}, err
		}
	}

	// if there was an error during the reconciliation, return
	if reconcilerErr != nil {
		if errors.Is(reconcilerErr, k3s.ErrServerNotReady) {
			log.V(1).Info("Server not ready, requeueing")
			return reconcile.Result{RequeueAfter: time.Second * 10}, nil
		}

		return reconcile.Result{}, reconcilerErr
	}

	// update Cluster if needed
	needsSpecUpdate := !equality.Semantic.DeepEqual(orig.Spec, cluster.Spec)
	needsLabelsUpdate := !equality.Semantic.DeepEqual(orig.Labels, cluster.Labels)

	if needsSpecUpdate || needsLabelsUpdate {
		log.Info("Updating Cluster")

		if err := c.Client.Update(ctx, &cluster); err != nil {
			return reconcile.Result{}, err
		}
	}

	return reconcile.Result{}, nil
}

func (c *Reconciler) restoreCluster(ctx context.Context, cluster *v1beta1.Cluster, eligibleRestore *v1beta1.EtcdRestore) (reconcile.Result, error) {
	log := ctrl.LoggerFrom(ctx).WithValues("EtcdRestore", eligibleRestore.Name)

	if !eligibleRestore.DeletionTimestamp.IsZero() {
		return c.finalizeRestore(ctx, eligibleRestore)
	}

	log.Info("Restoring cluster")

	origRestore := eligibleRestore.DeepCopy()
	origCluster := cluster.DeepCopy()

	// set the status to restore and active restore status to the restore obj name and update the cluster if only status changed
	cluster.Status.Phase = v1beta1.ClusterRestoring
	cluster.Status.ActiveRestoreRef = &corev1.LocalObjectReference{Name: eligibleRestore.Name}
	meta.SetStatusCondition(&cluster.Status.Conditions, metav1.Condition{
		Type:    ConditionReady,
		Status:  metav1.ConditionFalse,
		Reason:  ReasonRestoring,
		Message: "Cluster is being restored",
	})

	if !equality.Semantic.DeepEqual(cluster.Status, origCluster.Status) {
		if err := c.Client.Status().Update(ctx, cluster); err != nil {
			return reconcile.Result{}, err
		}
	}

	// Add the finalizer to the EtcdRestore to avoid deletion until restoration is completed or failed
	if controllerutil.AddFinalizer(eligibleRestore, etcdRestoreFinalizerName) {
		if err := c.Client.Update(ctx, eligibleRestore); err != nil {
			return reconcile.Result{}, err
		}

		return reconcile.Result{RequeueAfter: time.Second}, nil
	}

	restoreInProgress, restoreErr := c.restore(ctx, cluster, eligibleRestore)
	// update restore object status
	c.updateRestoreStatus(eligibleRestore, restoreErr)

	if !equality.Semantic.DeepEqual(eligibleRestore.Status, origRestore.Status) {
		if err := c.Client.Status().Update(ctx, eligibleRestore); err != nil {
			return reconcile.Result{}, err
		}
	}

	// update cluster status with restoration error or success
	if restoreErr != nil {
		// check if restore has a transient or in progress error
		if isRestoreUnknown(eligibleRestore) {
			if restoreInProgress {
				return reconcile.Result{RequeueAfter: 10 * time.Second}, nil
			}

			return reconcile.Result{}, restoreErr
		}

		cluster.Status.Phase = v1beta1.ClusterFailed
		meta.SetStatusCondition(&cluster.Status.Conditions, metav1.Condition{
			Type:    ConditionReady,
			Status:  metav1.ConditionFalse,
			Reason:  ReasonRestoringFailed,
			Message: restoreErr.Error(),
		})

		c.Eventf(cluster, nil, corev1.EventTypeWarning, ReasonRestoringFailed, ActionReconciling, restoreErr.Error())
	} else {
		cluster.Status.Phase = v1beta1.ClusterReady
		meta.SetStatusCondition(&cluster.Status.Conditions, metav1.Condition{
			Type:    ConditionReady,
			Status:  metav1.ConditionTrue,
			Reason:  RestoreReasonCompleted,
			Message: "Cluster successfully restored",
		})

		c.Eventf(cluster, nil, corev1.EventTypeNormal, RestoreReasonCompleted, ActionReconciling, "Cluster successfully restored")
	}

	// remove the active restore reference from the cluster
	cluster.Status.ActiveRestoreRef = nil

	if !equality.Semantic.DeepEqual(cluster.Status, origCluster.Status) {
		return reconcile.Result{}, c.Client.Status().Update(ctx, cluster)
	}

	return reconcile.Result{}, nil
}

func (c *Reconciler) reconcileCluster(ctx context.Context, cluster *v1beta1.Cluster) error {
	err := c.reconcile(ctx, cluster)
	c.updateStatus(ctx, cluster, err)

	return err
}

func (c *Reconciler) reconcile(ctx context.Context, cluster *v1beta1.Cluster) error {
	log := ctrl.LoggerFrom(ctx)

	if cluster.Labels == nil {
		cluster.Labels = map[string]string{}
	}

	cluster.Labels[ProviderLabelKey] = ProviderLabelValue

	var ns corev1.Namespace
	if err := c.Client.Get(ctx, client.ObjectKey{Name: cluster.Namespace}, &ns); err != nil {
		return err
	}

	policyName, found := ns.Labels[policy.PolicyNameLabelKey]
	cluster.Status.PolicyName = policyName

	// vcp is nil when the namespace is not bound to any VirtualClusterPolicy.
	var vcp *v1beta1.VirtualClusterPolicy

	if found && policyName != "" {
		vcp = &v1beta1.VirtualClusterPolicy{}
		if err := c.Client.Get(ctx, client.ObjectKey{Name: policyName}, vcp); err != nil {
			return err
		}
	}

	if err := validate(cluster, vcp); err != nil {
		return err
	}

	// A missing PriorityClass would make the server and agent pods fail admission on the next rollout,
	// so they are not touched until it exists.
	if priorityClassName := controller.PriorityClassName(cluster); priorityClassName != "" {
		var priorityClass schedulingv1.PriorityClass
		if err := c.Client.Get(ctx, client.ObjectKey{Name: priorityClassName}, &priorityClass); err != nil {
			if apierrors.IsNotFound(err) {
				return fmt.Errorf("%w: priorityClass %q not found", ErrClusterValidation, priorityClassName)
			}

			return err
		}
	}

	// if the Version is not specified we will try to use the same Kubernetes version of the host.
	// This version is stored in the Status object, and it will not be updated if already set.
	if cluster.Status.HostVersion == "" {
		log.V(1).Info("Cluster host version not set.")

		hostVersion, err := c.DiscoveryClient.ServerVersion()
		if err != nil {
			return err
		}

		// update Status HostVersion
		k8sVersion, _, _ := strings.Cut(hostVersion.GitVersion, "+")
		k8sVersion, _, _ = strings.Cut(k8sVersion, "-")
		cluster.Status.HostVersion = k8sVersion
	}

	token, err := c.token(ctx, cluster)
	if err != nil {
		return err
	}

	s := server.New(cluster, c.Client, token, c.K3SServerImage, c.K3SServerImagePullPolicy, c.ServerImagePullSecrets)

	cluster.Status.ClusterCIDR = cluster.Spec.ClusterCIDR
	if cluster.Status.ClusterCIDR == "" {
		cluster.Status.ClusterCIDR = defaultVirtualClusterCIDR
		if cluster.Spec.Mode == v1beta1.SharedClusterMode {
			cluster.Status.ClusterCIDR = defaultSharedClusterCIDR
		}
	}

	cluster.Status.ServiceCIDR = cluster.Spec.ServiceCIDR
	if cluster.Status.ServiceCIDR == "" {
		// in shared mode try to lookup the serviceCIDR
		if cluster.Spec.Mode == v1beta1.SharedClusterMode {
			log.V(1).Info("Looking up Service CIDR for shared mode")

			cluster.Status.ServiceCIDR, err = c.lookupServiceCIDR(ctx)
			if err != nil {
				log.Error(err, "error while looking up Cluster Service CIDR")

				cluster.Status.ServiceCIDR = defaultSharedServiceCIDR
			}
		}

		// virtual and hcp modes both run a self-contained K3s control plane and
		// need their own pod/service CIDR independent of the host cluster.
		if cluster.Spec.Mode == v1beta1.VirtualClusterMode || cluster.Spec.Mode == v1beta1.HCPClusterMode {
			log.V(1).Info("assign default service CIDR", "mode", cluster.Spec.Mode)

			cluster.Status.ServiceCIDR = defaultVirtualServiceCIDR
		}
	}

	if err := c.ensureNetworkPolicy(ctx, cluster); err != nil {
		return err
	}

	service, err := c.ensureClusterService(ctx, cluster)
	if err != nil {
		return err
	}

	serviceIP := service.Spec.ClusterIP

	// The LoadBalancer addresses are added to the server TLS SANs: wait for them before configuring
	// the servers, to avoid restarting them (and losing the data of ephemeral clusters) once assigned.
	exposeSANs := server.LoadBalancerSANs(service)
	if service.Spec.Type == corev1.ServiceTypeLoadBalancer && len(exposeSANs) == 0 {
		return fmt.Errorf("%w: waiting for the LoadBalancer address of the cluster service", k3s.ErrServerNotReady)
	}

	if err := c.ensureClusterConfigs(ctx, cluster, s, service); err != nil {
		return err
	}

	if err := c.ensureServerEntrypoint(ctx, cluster, s); err != nil {
		return err
	}

	if err := c.server(ctx, cluster, s, exposeSANs); err != nil {
		return err
	}

	if err := c.ensureAgent(ctx, cluster, serviceIP, token); err != nil {
		return err
	}

	if err := c.ensureIngress(ctx, cluster); err != nil {
		return err
	}

	if err := c.ensureBootstrapSecret(ctx, cluster, serviceIP, token); err != nil {
		return err
	}

	if err := c.bindClusterRoles(ctx, cluster); err != nil {
		return err
	}

	if err := c.ensureKubeconfigSecret(ctx, cluster, serviceIP); err != nil {
		return err
	}

	// In hcp mode, validate that the cluster has an externally-routable
	// API server endpoint (NodePort / LoadBalancer / Ingress) so external
	// workers can join. The join command itself is printed by the CLI
	// (`k3kcli cluster create` / `k3kcli kubeconfig generate`).
	// We also own the default/kubernetes Endpoints/EndpointSlice inside the
	// virtual cluster (the apiserver reconciler is disabled for HCP) so
	// external-node pods can reach the in-cluster apiserver ClusterIP.
	if cluster.Spec.Mode == v1beta1.HCPClusterMode {
		if err := c.ensureHCPKubernetesEndpointSlice(ctx, cluster); err != nil {
			return err
		}

		if err := c.ensureHCPKubernetesEndpoints(ctx, cluster); err != nil {
			return err
		}
	}

	// Important: if you need to call the Server API of the Virtual Cluster
	// this needs to be done AFTER he kubeconfig has been generated

	return c.ensureStorageClasses(ctx, cluster)
}

// ensureBootstrapSecret will create or update the Secret containing the bootstrap data from the k3s server
func (c *Reconciler) ensureBootstrapSecret(ctx context.Context, cluster *v1beta1.Cluster, serviceIP, token string) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring bootstrap secret")

	k3sClient := k3s.New(k3s.ClientConfig{
		ServerIP: serviceIP,
		Token:    token,
	})

	data, err := bootstrap.Fetch(ctx, k3sClient, cluster, c.RestCfg)
	if err != nil {
		return err
	}

	return bootstrap.SaveToSecret(ctx, c.Client, cluster, data)
}

// ensureKubeconfigSecret will create or update the Secret containing the kubeconfig data from the k3s server
func (c *Reconciler) ensureKubeconfigSecret(ctx context.Context, cluster *v1beta1.Cluster, serviceIP string) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring Kubeconfig Secret")

	adminKubeconfig := kubeconfig.New()

	kubeconfig, err := adminKubeconfig.Generate(ctx, c.Client, cluster, serviceIP)
	if err != nil {
		return err
	}

	kubeconfigData, err := clientcmd.Write(*kubeconfig)
	if err != nil {
		return err
	}

	kubeconfigSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      controller.SafeConcatNameWithPrefix(cluster.Name, "kubeconfig"),
			Namespace: cluster.Namespace,
		},
	}

	_, err = controllerutil.CreateOrUpdate(ctx, c.Client, kubeconfigSecret, func() error {
		if err := controllerutil.SetControllerReference(cluster, kubeconfigSecret, c.Client.Scheme()); err != nil {
			return err
		}

		kubeconfigSecret.Data = map[string][]byte{
			"kubeconfig.yaml": kubeconfigData,
		}

		return nil
	})

	return err
}

func (c *Reconciler) ensureClusterConfigs(ctx context.Context, cluster *v1beta1.Cluster, server *server.Server, service *corev1.Service) error {
	// In HCP mode the agents reach the servers through the host node IPs,
	// so these have to be valid for the server certificate.
	var nodeSANs []string

	if cluster.Spec.Mode == v1beta1.HCPClusterMode {
		var err error
		if nodeSANs, err = c.hostNodeIPs(ctx, cluster); err != nil {
			return err
		}
	}

	// init node config
	initServerConfig, err := server.Config(true, service, nodeSANs...)
	if err != nil {
		return err
	}

	currentInitServerConfig := initServerConfig.DeepCopy()

	_, err = controllerutil.CreateOrUpdate(ctx, c.Client, currentInitServerConfig, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentInitServerConfig, c.Client.Scheme()); err != nil {
			return err
		}

		currentInitServerConfig.Data = initServerConfig.Data

		return nil
	})
	if err != nil {
		return err
	}

	// servers configuration
	serverConfig, err := server.Config(false, service, nodeSANs...)
	if err != nil {
		return err
	}

	currentServerConfig := serverConfig.DeepCopy()

	_, err = controllerutil.CreateOrUpdate(ctx, c.Client, currentServerConfig, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentServerConfig, c.Client.Scheme()); err != nil {
			return err
		}

		currentServerConfig.Data = serverConfig.Data

		return nil
	})
	if err != nil {
		return err
	}

	return nil
}

func (c *Reconciler) ensureNetworkPolicy(ctx context.Context, cluster *v1beta1.Cluster) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring network policy")

	networkPolicyName := controller.SafeConcatNameWithPrefix(cluster.Name)

	// network policies are managed by the Policy -> delete the one created as a standalone cluster
	if cluster.Status.PolicyName != "" {
		netpol := &networkingv1.NetworkPolicy{
			ObjectMeta: metav1.ObjectMeta{
				Name:      networkPolicyName,
				Namespace: cluster.Namespace,
			},
		}

		return client.IgnoreNotFound(c.Client.Delete(ctx, netpol))
	}

	cidrList, err := policy.FindPodCIDRs(ctx, c.Client, c.ClusterCIDR)
	if err != nil {
		return err
	}

	expectedNetworkPolicy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      controller.SafeConcatNameWithPrefix(cluster.Name),
			Namespace: cluster.Namespace,
		},
		TypeMeta: metav1.TypeMeta{
			Kind:       "NetworkPolicy",
			APIVersion: "networking.k8s.io/v1",
		},
		Spec: policy.IsolationNetworkPolicySpec(cluster.Namespace, cidrList),
	}

	currentNetworkPolicy := expectedNetworkPolicy.DeepCopy()

	result, err := controllerutil.CreateOrUpdate(ctx, c.Client, currentNetworkPolicy, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentNetworkPolicy, c.Client.Scheme()); err != nil {
			return err
		}

		currentNetworkPolicy.Spec = expectedNetworkPolicy.Spec

		return nil
	})
	if err != nil {
		return err
	}

	key := client.ObjectKeyFromObject(currentNetworkPolicy)
	if result != controllerutil.OperationResultNone {
		log.V(1).Info("Cluster network policy updated", "key", key, "result", result)
	}

	return nil
}

func (c *Reconciler) ensureClusterService(ctx context.Context, cluster *v1beta1.Cluster) (*corev1.Service, error) {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring Cluster Service")

	expectedService := server.Service(cluster)
	currentService := expectedService.DeepCopy()

	result, err := controllerutil.CreateOrUpdate(ctx, c.Client, currentService, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentService, c.Client.Scheme()); err != nil {
			return err
		}

		// Retain existing annotations but overwrite with our generated
		// annotations.
		if currentService.Annotations == nil {
			currentService.Annotations = expectedService.Annotations
		} else {
			maps.Copy(currentService.Annotations, expectedService.Annotations)
		}

		currentService.Spec = expectedService.Spec

		return nil
	})
	if err != nil {
		return nil, err
	}

	key := client.ObjectKeyFromObject(currentService)
	if result != controllerutil.OperationResultNone {
		log.V(1).Info("Cluster service updated", "key", key, "result", result)
	}

	return currentService, nil
}

func (c *Reconciler) ensureIngress(ctx context.Context, cluster *v1beta1.Cluster) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring cluster ingress")

	expectedServerIngress := server.Ingress(cluster)

	// delete existing Ingress if Expose or IngressConfig are nil
	if cluster.Spec.Expose == nil || cluster.Spec.Expose.Ingress == nil {
		err := c.Client.Delete(ctx, &expectedServerIngress)
		return client.IgnoreNotFound(err)
	}

	currentServerIngress := expectedServerIngress.DeepCopy()

	result, err := controllerutil.CreateOrUpdate(ctx, c.Client, currentServerIngress, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentServerIngress, c.Client.Scheme()); err != nil {
			return err
		}

		currentServerIngress.Spec = expectedServerIngress.Spec
		currentServerIngress.Annotations = expectedServerIngress.Annotations

		return nil
	})
	if err != nil {
		return err
	}

	key := client.ObjectKeyFromObject(currentServerIngress)
	if result != controllerutil.OperationResultNone {
		log.V(1).Info("Cluster ingress updated", "key", key, "result", result)
	}

	return nil
}

func (c *Reconciler) ensureStorageClasses(ctx context.Context, cluster *v1beta1.Cluster) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Ensuring cluster StorageClasses")

	virtualClient, err := newVirtualClient(ctx, c.Client, cluster.Name, cluster.Namespace)
	if err != nil {
		return fmt.Errorf("failed creating virtual client: %w", err)
	}

	appliedSync := controller.AppliedSync(cluster)

	// If storageclass sync is disabled, clean up any managed storage classes.
	if appliedSync == nil || !appliedSync.StorageClasses.Enabled {
		err := virtualClient.DeleteAllOf(ctx, &storagev1.StorageClass{}, client.MatchingLabels{SyncSourceLabelKey: SyncSourceHostLabel})
		return client.IgnoreNotFound(err)
	}

	var hostStorageClasses storagev1.StorageClassList
	if err := c.Client.List(ctx, &hostStorageClasses); err != nil {
		return fmt.Errorf("failed listing host storageclasses: %w", err)
	}

	// filter the StorageClasses disabled for the sync, and the one not matching the selector
	filteredHostStorageClasses := make(map[string]storagev1.StorageClass)

	for _, sc := range hostStorageClasses.Items {
		syncEnabled, found := sc.Labels[SyncEnabledLabelKey]

		// if sync is disabled -> continue
		if found && syncEnabled != "true" {
			log.V(1).Info("sync is disabled", "sc-name", sc.Name)
			continue
		}

		// if selector doesn't match -> continue
		// an empty selector matches everything
		if !controller.FilterResources(ctx, &sc, appliedSync.StorageClasses.Enabled, appliedSync.StorageClasses.Selector, appliedSync.StorageClasses.LabelSelector) { //nolint:staticcheck
			log.V(1).Info("selector not matching", "sc-name", sc.Name)
			continue
		}

		log.V(1).Info("keeping storageclass", "sc-name", sc.Name)

		filteredHostStorageClasses[sc.Name] = sc
	}

	var virtStorageClasses storagev1.StorageClassList
	if err = virtualClient.List(ctx, &virtStorageClasses, client.MatchingLabels{SyncSourceLabelKey: SyncSourceHostLabel}); err != nil {
		return fmt.Errorf("failed listing virtual storageclasses: %w", err)
	}

	// delete StorageClasses with the sync disabled

	for _, sc := range virtStorageClasses.Items {
		if _, found := filteredHostStorageClasses[sc.Name]; !found {
			log.V(1).Info("deleting storageclass", "sc-name", sc.Name)

			if errDelete := virtualClient.Delete(ctx, &sc); errDelete != nil {
				log.Error(errDelete, "failed to delete virtual storageclass", "name", sc.Name)
				err = errors.Join(err, errDelete)
			}
		}
	}

	for _, hostSc := range filteredHostStorageClasses {
		log.V(1).Info("updating storageclass", "sc-name", hostSc.Name)

		virtualSc := hostSc.DeepCopy()

		virtualSc.ObjectMeta = metav1.ObjectMeta{
			Name:        hostSc.Name,
			Labels:      hostSc.Labels,
			Annotations: hostSc.Annotations,
		}

		_, errCreateOrUpdate := controllerutil.CreateOrUpdate(ctx, virtualClient, virtualSc, func() error {
			virtualSc.Annotations = hostSc.Annotations

			virtualSc.Labels = hostSc.Labels
			if len(virtualSc.Labels) == 0 {
				virtualSc.Labels = make(map[string]string)
			}

			virtualSc.Labels[SyncSourceLabelKey] = SyncSourceHostLabel

			virtualSc.Provisioner = hostSc.Provisioner
			virtualSc.Parameters = hostSc.Parameters
			virtualSc.ReclaimPolicy = hostSc.ReclaimPolicy
			virtualSc.MountOptions = hostSc.MountOptions
			virtualSc.AllowVolumeExpansion = hostSc.AllowVolumeExpansion
			virtualSc.VolumeBindingMode = hostSc.VolumeBindingMode
			virtualSc.AllowedTopologies = hostSc.AllowedTopologies

			return nil
		})
		if errCreateOrUpdate != nil {
			log.Error(errCreateOrUpdate, "failed to create or update virtual storageclass", "name", virtualSc.Name)
			err = errors.Join(err, errCreateOrUpdate)
		}
	}

	if err != nil {
		return fmt.Errorf("failed to sync storageclasses: %w", err)
	}

	return nil
}

func (c *Reconciler) server(ctx context.Context, cluster *v1beta1.Cluster, server *server.Server, exposeSANs []string) error {
	log := ctrl.LoggerFrom(ctx)

	// create headless service for the statefulset
	serverStatefulService := server.StatefulServerService()
	if err := controllerutil.SetControllerReference(cluster, serverStatefulService, c.Client.Scheme()); err != nil {
		return err
	}

	if err := c.Client.Create(ctx, serverStatefulService); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
	}

	expectedServerStatefulSet, err := server.StatefulServer(ctx, exposeSANs)
	if err != nil {
		return err
	}

	// Add the finalizer to the StatefulSet so the statefulset controller can handle cleanup.
	controllerutil.AddFinalizer(expectedServerStatefulSet, etcdPodFinalizerName)

	currentServerStatefulSet := expectedServerStatefulSet.DeepCopy()
	result, err := controllerutil.CreateOrUpdate(ctx, c.Client, currentServerStatefulSet, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentServerStatefulSet, c.Client.Scheme()); err != nil {
			return err
		}

		currentServerStatefulSet.Spec = expectedServerStatefulSet.Spec

		return nil
	})

	if result != controllerutil.OperationResultNone {
		key := client.ObjectKeyFromObject(currentServerStatefulSet)
		log.V(1).Info("Ensuring server StatefulSet", "key", key, "result", result)
	}

	return err
}

func (c *Reconciler) bindClusterRoles(ctx context.Context, cluster *v1beta1.Cluster) error {
	clusterRoles := []string{"k3k-kubelet-node", "k3k-priorityclass"}

	var err error

	for _, clusterRole := range clusterRoles {
		var clusterRoleBinding rbacv1.ClusterRoleBinding
		if getErr := c.Client.Get(ctx, types.NamespacedName{Name: clusterRole}, &clusterRoleBinding); getErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to get or find %s ClusterRoleBinding: %w", clusterRole, getErr))
			continue
		}

		clusterSubject := rbacv1.Subject{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      controller.SafeConcatNameWithPrefix(cluster.Name, agent.SharedNodeAgentName),
			Namespace: cluster.Namespace,
		}

		if !slices.Contains(clusterRoleBinding.Subjects, clusterSubject) {
			clusterRoleBinding.Subjects = append(clusterRoleBinding.Subjects, clusterSubject)

			if updateErr := c.Client.Update(ctx, &clusterRoleBinding); updateErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to update %s ClusterRoleBinding: %w", clusterRole, updateErr))
			}
		}
	}

	return err
}

func (c *Reconciler) ensureAgent(ctx context.Context, cluster *v1beta1.Cluster, serviceIP, token string) error {
	// hcp mode is BYO-node by design: external (out-of-host-cluster) nodes
	// join using the standard K3s installer command, which is printed by
	// `k3kcli cluster create` / `k3kcli kubeconfig generate`. k3k therefore
	// does not provision any agent pods on the host cluster.
	if cluster.Spec.Mode == v1beta1.HCPClusterMode {
		return nil
	}

	config := agent.NewConfig(cluster, c.Client)

	var agentEnsurer agent.ResourceEnsurer
	if cluster.Spec.Mode == agent.VirtualNodeMode {
		agentEnsurer = agent.NewVirtualAgent(config, serviceIP, token, c.VirtualAgentImage, c.VirtualAgentImagePullPolicy, c.AgentImagePullSecrets, c.EventRecorder)
	} else {
		// Assign port from pool if shared agent enabled mirroring of host nodes
		kubeletPort := 10250

		if cluster.Spec.MirrorHostNodes {
			var err error

			kubeletPort, err = c.PortAllocator.AllocateKubeletPort(ctx, cluster.Name, cluster.Namespace)
			if err != nil {
				return err
			}

			cluster.Status.KubeletPort = kubeletPort
		}

		agentEnsurer = agent.NewSharedAgent(config, serviceIP, c.SharedAgentImage, c.SharedAgentImagePullPolicy, token, kubeletPort, c.AgentImagePullSecrets)
	}

	return agentEnsurer.EnsureResources(ctx)
}

// validate validates a Cluster before reconciling it. The policy is nil when the namespace
// of the Cluster is not bound to any VirtualClusterPolicy: only the checks that depend on it
// are skipped in that case.
func validate(cluster *v1beta1.Cluster, policy *v1beta1.VirtualClusterPolicy) error {
	if cluster.Name == ClusterInvalidName {
		return fmt.Errorf("%w: invalid cluster name %q", ErrClusterValidation, cluster.Name)
	}

	if policy != nil && cluster.Spec.Mode != policy.Spec.AllowedMode {
		return fmt.Errorf("%w: mode %q is not allowed by the policy %q", ErrClusterValidation, cluster.Spec.Mode, policy.Name)
	}

	// referenced Secrets are only read from the Cluster namespace
	if ref := cluster.Spec.TokenSecretRef; ref != nil && ref.Namespace != "" && ref.Namespace != cluster.Namespace {
		return fmt.Errorf("%w: spec.tokenSecretRef.namespace must be empty or %q", ErrClusterValidation, cluster.Namespace)
	}

	for _, addon := range cluster.Spec.Addons {
		if addon.SecretNamespace != "" && addon.SecretNamespace != cluster.Namespace {
			return fmt.Errorf("%w: spec.addons secretNamespace of %q must be empty or %q", ErrClusterValidation, addon.SecretRef, cluster.Namespace)
		}
	}

	if cluster.Spec.CustomCAs != nil && cluster.Spec.CustomCAs.Enabled {
		if err := validateCustomCACerts(cluster.Spec.CustomCAs.Sources); err != nil {
			return fmt.Errorf("%w: %w", ErrClusterValidation, err)
		}
	}

	if size := cluster.Spec.Persistence.StorageRequestSize; size != nil && size.Sign() <= 0 {
		return fmt.Errorf("%w: persistence.storageRequestSize must be greater than zero, got %q", ErrClusterValidation, size.String())
	}

	// The Ingress hosts are taken from the tlsSANs, and the IP addresses are not valid.
	// Without at least one DNS name the generated Ingress would have no rules,
	// and the API server would reject it.
	if cluster.Spec.Expose != nil && cluster.Spec.Expose.Ingress != nil {
		hosts := controller.FilterDNSNames(cluster.Spec.TLSSANs)
		if len(hosts) == 0 {
			return fmt.Errorf("%w: expose.ingress requires at least one DNS name in spec.tlsSANs to use as the ingress host", ErrClusterValidation)
		}
	}

	if cluster.Spec.Sync != nil {
		if err := validateSyncConfiguration(cluster.Spec.Sync); err != nil {
			return fmt.Errorf("%w: spec.%w", ErrClusterValidation, err)
		}
	}

	if policy != nil && policy.Spec.Sync != nil {
		if err := validateSyncConfiguration(policy.Spec.Sync); err != nil {
			return fmt.Errorf("%w: policy %q spec.%w", ErrClusterValidation, policy.Name, err)
		}
	}

	return nil
}

// lookupServiceCIDR attempts to determine the cluster's service CIDR.
// It first reads the default 'kubernetes' ServiceCIDR object (Kubernetes 1.33+).
// If that fails, it attempts to create a failing Service (with an invalid cluster IP) and extracts the expected CIDR from the resulting error.
// If that fails too, it searches the 'kube-apiserver' Pod's arguments for the --service-cluster-ip-range flag.
func (c *Reconciler) lookupServiceCIDR(ctx context.Context) (string, error) {
	log := ctrl.LoggerFrom(ctx)

	// The apiserver publishes its --service-cluster-ip-range as the default ServiceCIDR, named 'kubernetes'.
	// With the IPAddress allocator (default since 1.33) the failing Service error doesn't report the valid range anymore.

	log.V(1).Info("Looking up Service CIDR from the default ServiceCIDR")

	var defaultServiceCIDR networkingv1.ServiceCIDR

	err := c.Client.Get(ctx, types.NamespacedName{Name: "kubernetes"}, &defaultServiceCIDR)
	if err != nil {
		log.V(1).Info("Default ServiceCIDR not available: " + err.Error())
	}

	if err == nil && len(defaultServiceCIDR.Spec.CIDRs) > 0 {
		// on dual-stack hosts the first CIDR is the primary IP family
		serviceCIDR := defaultServiceCIDR.Spec.CIDRs[0]
		log.V(1).Info("Found Service CIDR from the default ServiceCIDR: " + serviceCIDR)

		_, serviceCIDRAddr, err := net.ParseCIDR(serviceCIDR)
		if err != nil {
			return "", err
		}

		return serviceCIDRAddr.String(), nil
	}

	// Try to look for the serviceCIDR creating a failing service.
	// The error should contain the expected serviceCIDR

	log.V(1).Info("Looking up Service CIDR from a failing service creation")

	failingSvc := corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "fail", Namespace: "default"},
		Spec:       corev1.ServiceSpec{ClusterIP: "1.1.1.1"},
	}

	if err := c.Client.Create(ctx, &failingSvc); err != nil {
		splittedErrMsg := strings.Split(err.Error(), "The range of valid IPs is ")

		if len(splittedErrMsg) > 1 {
			serviceCIDR := strings.TrimSpace(splittedErrMsg[1])
			log.V(1).Info("Found Service CIDR from failing service creation: " + serviceCIDR)

			// validate serviceCIDR
			_, serviceCIDRAddr, err := net.ParseCIDR(serviceCIDR)
			if err != nil {
				return "", err
			}

			return serviceCIDRAddr.String(), nil
		}
	}

	// Try to look for the the kube-apiserver Pod, and look for the '--service-cluster-ip-range' flag.

	log.V(1).Info("Looking up Service CIDR from kube-apiserver pod")

	matchingLabels := client.MatchingLabels(map[string]string{
		"component": "kube-apiserver",
		"tier":      "control-plane",
	})
	listOpts := &client.ListOptions{Namespace: "kube-system"}
	matchingLabels.ApplyToList(listOpts)

	var podList corev1.PodList
	if err := c.Client.List(ctx, &podList, listOpts); err != nil {
		if !apierrors.IsNotFound(err) {
			return "", err
		}
	}

	if len(podList.Items) > 0 {
		apiServerPod := podList.Items[0]
		apiServerArgs := apiServerPod.Spec.Containers[0].Args

		for _, arg := range apiServerArgs {
			if strings.HasPrefix(arg, "--service-cluster-ip-range=") {
				serviceCIDR := strings.TrimPrefix(arg, "--service-cluster-ip-range=")
				log.V(1).Info("Found Service CIDR from kube-apiserver pod: " + serviceCIDR)

				// validate serviceCIDR
				_, serviceCIDRAddr, err := net.ParseCIDR(serviceCIDR)
				if err != nil {
					log.Error(err, "Service CIDR is not valid")
					break
				}

				return serviceCIDRAddr.String(), nil
			}
		}
	}

	log.Info("cannot find serviceCIDR from lookup")

	return "", nil
}

// validateCustomCACerts will make sure that all the cert secrets exists
func validateCustomCACerts(credentialSources v1beta1.CredentialSources) error {
	if credentialSources.ClientCA.SecretName == "" ||
		credentialSources.ServerCA.SecretName == "" ||
		credentialSources.EtcdPeerCA.SecretName == "" ||
		credentialSources.EtcdServerCA.SecretName == "" ||
		credentialSources.RequestHeaderCA.SecretName == "" ||
		credentialSources.ServiceAccountToken.SecretName == "" {
		return ErrCustomCACertSecretMissing
	}

	return nil
}

func validateSyncConfiguration(sync *v1beta1.SyncConfig) error {
	selectors := []struct {
		field         string
		labelSelector *metav1.LabelSelector
	}{
		{"configMaps", sync.ConfigMaps.LabelSelector},
		{"endpointSlices", sync.EndpointSlices.LabelSelector},
		{"ingresses", sync.Ingresses.LabelSelector},
		{"persistentVolumeClaims", sync.PersistentVolumeClaims.LabelSelector},
		{"priorityClasses", sync.PriorityClasses.LabelSelector},
		{"secrets", sync.Secrets.LabelSelector},
		{"services", sync.Services.LabelSelector},
		{"storageClasses", sync.StorageClasses.LabelSelector},
	}

	for _, s := range selectors {
		if _, err := metav1.LabelSelectorAsSelector(s.labelSelector); err != nil {
			return fmt.Errorf("sync.%s.labelSelector is invalid: %w", s.field, err)
		}
	}

	return nil
}

func (c *Reconciler) ensureServerEntrypoint(ctx context.Context, cluster *v1beta1.Cluster, server *server.Server) error {
	entrypointSecret, err := server.Entrypoint()
	if err != nil {
		return err
	}

	currentEntrypointSecret := entrypointSecret.DeepCopy()

	_, err = controllerutil.CreateOrUpdate(ctx, c.Client, currentEntrypointSecret, func() error {
		if err := controllerutil.SetControllerReference(cluster, currentEntrypointSecret, c.Client.Scheme()); err != nil {
			return err
		}

		currentEntrypointSecret.Data = entrypointSecret.Data

		return nil
	})

	return err
}
