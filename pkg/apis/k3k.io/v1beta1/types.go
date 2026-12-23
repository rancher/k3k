package v1beta1

import (
	"k8s.io/apimachinery/pkg/api/resource"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:JSONPath=".spec.mode",name=Mode,type=string
// +kubebuilder:printcolumn:JSONPath=".status.phase",name="Status",type="string"
// +kubebuilder:printcolumn:JSONPath=".status.policyName",name=Policy,type=string

// Cluster defines a virtual Kubernetes cluster managed by k3k.
// It specifies the desired state of a virtual cluster, including version, node configuration, and networking.
// k3k uses this to provision and manage these virtual clusters.
type Cluster struct {
	metav1.ObjectMeta `json:"metadata,omitempty"`
	metav1.TypeMeta   `json:",inline"`

	// Spec defines the desired state of the Cluster.
	//
	// +kubebuilder:default={}
	// +optional
	Spec ClusterSpec `json:"spec"`

	// Status reflects the observed state of the Cluster.
	//
	// +kubebuilder:default={}
	// +optional
	Status ClusterStatus `json:"status,omitempty"`
}

// ClusterSpec defines the desired state of a virtual Kubernetes cluster.
type ClusterSpec struct {
	// Version is the K3s version to use for the virtual nodes.
	// It should follow the K3s versioning convention (e.g., v1.28.2-k3s1).
	// If not specified, the Kubernetes version of the host node will be used.
	//
	// +optional
	Version string `json:"version,omitempty"`

	// Mode specifies the cluster provisioning mode. This field is immutable.
	//
	// +kubebuilder:default=shared
	// +kubebuilder:validation:Enum=shared;virtual;hcp
	// +k8s:immutable
	// +optional
	Mode ClusterMode `json:"mode,omitempty"`

	// Servers specifies the number of K3s pods to run in server (control plane) mode.
	// Must be at least 1. Defaults to 1.
	//
	// +kubebuilder:validation:XValidation:message="cluster must have at least one server",rule="self >= 1"
	// +kubebuilder:default=1
	// +optional
	Servers *int32 `json:"servers"`

	// Agents specifies the number of K3s pods to run in agent (worker) mode.
	// Must be 0 or greater. Defaults to 0.
	// This field is ignored in "shared" and "hcp" modes.
	//
	// +kubebuilder:default=0
	// +kubebuilder:validation:XValidation:message="invalid value for agents",rule="self >= 0"
	// +optional
	Agents *int32 `json:"agents"`

	// ClusterCIDR is the CIDR range for pod IPs.
	// Defaults to 10.42.0.0/16 in shared mode and 10.52.0.0/16 in virtual mode.
	// This field is immutable.
	//
	// +k8s:immutable
	// +optional
	ClusterCIDR string `json:"clusterCIDR,omitempty"`

	// ServiceCIDR is the CIDR range for service IPs.
	// Defaults to 10.43.0.0/16 in shared mode and 10.53.0.0/16 in virtual mode.
	// This field is immutable.
	//
	// +k8s:immutable
	// +optional
	ServiceCIDR string `json:"serviceCIDR,omitempty"`

	// ClusterDNS is the IP address for the CoreDNS service.
	// Must be within the ServiceCIDR range. Defaults to 10.43.0.10.
	// This field is immutable.
	//
	// +k8s:immutable
	// +optional
	ClusterDNS string `json:"clusterDNS,omitempty"`

	// Persistence specifies options for persisting etcd data.
	// Defaults to dynamic persistence, which uses a PersistentVolumeClaim to provide data persistence.
	// A default StorageClass is required for dynamic persistence.
	//
	// +optional
	Persistence PersistenceConfig `json:"persistence"`

	// Expose specifies options for exposing the API server.
	// By default, it's only exposed as a ClusterIP.
	//
	// +kubebuilder:validation:XValidation:rule="[has(self.ingress), has(self.loadBalancer), has(self.nodePort)].filter(x, x).size() <= 1",message="ingress, loadbalancer and nodePort are mutually exclusive; only one can be set"
	// +optional
	Expose *ExposeConfig `json:"expose,omitempty"`

	// NodeSelector specifies node labels to constrain where server/agent pods are scheduled.
	// In "shared" mode, this also applies to workloads.
	//
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// PriorityClass specifies the priorityClassName for server/agent pods.
	// In "shared" mode, this also applies to workloads.
	//
	// +optional
	PriorityClass string `json:"priorityClass,omitempty"`

	// TokenSecretRef is a Secret reference containing the token used by worker nodes to join the cluster.
	// The Secret must have a "token" field in its data, and be in the same namespace as the Cluster.
	//
	// +optional
	TokenSecretRef *corev1.SecretReference `json:"tokenSecretRef,omitempty"`

	// TLSSANs specifies subject alternative names for the K3s server certificate.
	//
	// +optional
	TLSSANs []string `json:"tlsSANs,omitempty"`

	// ServerArgs specifies ordered key-value pairs for K3s server pods.
	// Example: ["--tls-san=example.com"]
	//
	// +optional
	ServerArgs []string `json:"serverArgs,omitempty"`

	// AgentArgs specifies ordered key-value pairs for K3s agent pods.
	// Example: ["--node-name=my-agent-node"]
	//
	// +optional
	AgentArgs []string `json:"agentArgs,omitempty"`

	// ServerEnvs specifies list of environment variables to set in the server pod.
	//
	// +optional
	ServerEnvs []corev1.EnvVar `json:"serverEnvs,omitempty"`

	// AgentEnvs specifies list of environment variables to set in the agent pod.
	//
	// +optional
	AgentEnvs []corev1.EnvVar `json:"agentEnvs,omitempty"`

	// Addons specifies secrets containing raw YAML to deploy on cluster startup.
	//
	// +optional
	Addons []Addon `json:"addons,omitempty"`

	// ServerLimit specifies resource limits for server nodes.
	//
	// +optional
	ServerLimit corev1.ResourceList `json:"serverLimit,omitempty"`

	// WorkerLimit specifies resource limits for agent nodes.
	//
	// +optional
	WorkerLimit corev1.ResourceList `json:"workerLimit,omitempty"`

	// ServerResources specifies resources limits and requests for server nodes.
	//
	// +optional
	ServerResources *corev1.ResourceRequirements `json:"serverResources,omitempty"`

	// WorkerResources specifies resources limits and requests for worker nodes.
	//
	// +optional
	WorkerResources *corev1.ResourceRequirements `json:"workerResources,omitempty"`

	// ServerAffinity specifies the affinity rules for server pods.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	ServerAffinity *corev1.Affinity `json:"serverAffinity,omitempty"`

	// AgentAffinity specifies the affinity rules for agent pods.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	AgentAffinity *corev1.Affinity `json:"agentAffinity,omitempty"`

	// MirrorHostNodes controls whether node objects from the host cluster
	// are mirrored into the virtual cluster.
	//
	// +optional
	MirrorHostNodes bool `json:"mirrorHostNodes,omitempty"`

	// CustomCAs specifies the cert/key pairs for custom CA certificates.
	//
	// +optional
	CustomCAs *CustomCAs `json:"customCAs,omitempty"`

	// Sync specifies the resources types that will be synced from virtual cluster to host cluster.
	//
	// +kubebuilder:default={}
	// +optional
	Sync *SyncConfig `json:"sync,omitempty"`

	// SecretMounts specifies a list of secrets to mount into server and agent pods.
	// Each entry defines a secret and its mount path within the pods.
	//
	// +optional
	SecretMounts []SecretMount `json:"secretMounts,omitempty"`

	// PodSecurityContext specifies custom PodSecurityContext to be added
	// to the agent and server pods of the cluster in virtual or shared mode.
	//
	// +optional
	PodSecurityContext *corev1.PodSecurityContext `json:"podSecurityContext,omitempty"`

	// SecurityContext specifies custom container SecurityContext to be added
	// to the agent and server containers of the cluster in virtual or shared mode.
	// This option will override the SecurityContext set by default for virtual mode.
	//
	// +optional
	SecurityContext *corev1.SecurityContext `json:"securityContext,omitempty"`

	// RuntimeClassName specifies alternative runtime class for the
	// agent and server pods of the cluster in virtual or shared mode.
	//
	// +optional
	RuntimeClassName *string `json:"runtimeClassName,omitempty"`

	// HostUsers sets the user namespace for server and agent pods.
	// If set to true or not present, the pod will be run in the host user namespace.
	// When set to false, a new userns is created for the pod.
	// This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature.
	//
	// +optional
	HostUsers *bool `json:"hostUsers,omitempty"`

	// AllowedHostSchedulers is the list of host cluster schedulers that workloads can request
	// with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,
	// where the requested scheduler is set on the Pod synced to the host cluster.
	// Pods requesting a scheduler that is not in this list are not synced.
	// This list is only checked against the annotation and has nothing to do with the
	// Pod's spec.schedulerName field, which is still handled by the virtual cluster.
	//
	// +optional
	AllowedHostSchedulers []string `json:"allowedHostSchedulers,omitempty"`
}

// SecretMount defines a secret to be mounted into server or agent pods,
// allowing for custom configurations, certificates, or other sensitive data.
type SecretMount struct {
	// Embeds SecretName, Items, DefaultMode, and Optional
	corev1.SecretVolumeSource `json:",inline"`
	// Name is the name of the secret mount volume that will be used
	// as the name of volume and volume mount for the server or agent pod
	// if empty then the secret name will be used instead.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +optional
	Name string `json:"name,omitempty"`
	// MountPath is the path within server and agent pods where the
	// secret contents will be mounted.
	//
	// +optional
	MountPath string `json:"mountPath,omitempty"`
	// SubPath is an optional path within the secret to mount instead of the root.
	// When specified, only the specified key from the secret will be mounted as a file
	// at MountPath, keeping the parent directory writable.
	//
	// +optional
	SubPath string `json:"subPath,omitempty"`
	// Role is the type of the k3k pod that will be used to mount the secret.
	//
	// +kubebuilder:validation:Enum=server;agent;all
	// +optional
	Role string `json:"role,omitempty"`
}

// SyncConfig will contain the resources that should be synced from virtual cluster to host cluster.
type SyncConfig struct {
	// Services resources sync configuration.
	//
	// +kubebuilder:default={"enabled": true}
	// +optional
	Services ServiceSyncConfig `json:"services"`
	// EndpointSlices resources sync configuration.
	//
	// +kubebuilder:default={"enabled": false}
	// +optional
	EndpointSlices EndpointSliceSyncConfig `json:"endpointSlices"`
	// ConfigMaps resources sync configuration.
	//
	// +kubebuilder:default={"enabled": true}
	// +optional
	ConfigMaps ConfigMapSyncConfig `json:"configMaps"`
	// Secrets resources sync configuration.
	//
	// +kubebuilder:default={"enabled": true}
	// +optional
	Secrets SecretSyncConfig `json:"secrets"`
	// Ingresses resources sync configuration.
	//
	// +kubebuilder:default={"enabled": false}
	// +optional
	Ingresses IngressSyncConfig `json:"ingresses"`
	// PersistentVolumeClaims resources sync configuration.
	//
	// +kubebuilder:default={"enabled": true}
	// +optional
	PersistentVolumeClaims PersistentVolumeClaimSyncConfig `json:"persistentVolumeClaims"`
	// PriorityClasses resources sync configuration.
	//
	// +kubebuilder:default={"enabled": false}
	// +optional
	PriorityClasses PriorityClassSyncConfig `json:"priorityClasses"`
	// StorageClasses resources sync configuration.
	//
	// +kubebuilder:default={"enabled": false}
	// +optional
	StorageClasses StorageClassSyncConfig `json:"storageClasses"`
}

// SecretSyncConfig specifies the sync options for Secrets.
type SecretSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=true
	// +optional
	Enabled bool `json:"enabled,omitempty"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// ServiceSyncConfig specifies the sync options for Services.
type ServiceSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=true
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// EndpointSliceSyncConfig specifies the sync options for EndpointSlices.
type EndpointSliceSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=false
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// ConfigMapSyncConfig specifies the sync options for ConfigMaps.
type ConfigMapSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=true
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// IngressSyncConfig specifies the sync options for Ingresses.
type IngressSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=false
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// DisableTLSSecretTranslation is an on/off switch for translating TLS secrets
	// from virtual cluster to host cluster
	//
	// +kubebuilder:default=false
	// +optional
	DisableTLSSecretTranslation bool `json:"disableTLSSecretTranslation,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// PersistentVolumeClaimSyncConfig specifies the sync options for PersistentVolumeClaims.
type PersistentVolumeClaimSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=true
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// PriorityClassSyncConfig specifies the sync options for PriorityClasses.
type PriorityClassSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=false
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// StorageClassSyncConfig specifies the sync options for StorageClasses.
type StorageClassSyncConfig struct {
	// Enabled is an on/off switch for syncing resources.
	//
	// +kubebuilder:default=false
	// +required
	Enabled bool `json:"enabled"`

	// Selector specifies set of labels of the resources that will be synced, if empty
	// then all resources of the given type will be synced.
	//
	// Deprecated: use LabelSelector instead.
	//
	// +optional
	Selector map[string]string `json:"selector,omitempty"`

	// LabelSelector is a set-based label selector of the resources that will be synced.
	// It is combined with Selector, and resources must match both to be synced.
	// If empty then all resources of the given type will be synced.
	//
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`

	// SkipFinalizer is an on/off switch for allowing best effort
	// deletion of synced resource, if allowed then the controller will
	// skip adding finalizer on the virtual resource and rely on best effort
	// deletion of the synced resources.
	//
	// +optional
	SkipFinalizer bool `json:"skipFinalizer,omitempty"`
}

// ClusterMode is the possible provisioning mode of a Cluster.
//
// Supported values: `shared`, `virtual`, `hcp`.
type ClusterMode string

const (
	// SharedClusterMode represents a cluster that shares resources with the host node.
	SharedClusterMode = ClusterMode("shared")

	// VirtualClusterMode represents a cluster that runs in a virtual environment.
	VirtualClusterMode = ClusterMode("virtual")

	// HCPClusterMode represents a Hosted Control Plane: an agentless K3s control
	// plane managed by k3k inside the host cluster. End users join their own
	// external nodes (BYO) using the standard K3s installer command.
	HCPClusterMode = ClusterMode("hcp")
)

// PersistenceMode is the storage mode of a Cluster.
//
// +kubebuilder:default="dynamic"
type PersistenceMode string

const (
	// EphemeralPersistenceMode represents a cluster with no data persistence.
	EphemeralPersistenceMode = PersistenceMode("ephemeral")

	// DynamicPersistenceMode represents a cluster with dynamic data persistence using a PVC.
	DynamicPersistenceMode = PersistenceMode("dynamic")
)

// Addon specifies a Secret containing YAML to be deployed on cluster startup.
type Addon struct {
	// SecretNamespace is the namespace of the Secret. It must be empty or the namespace of the Cluster.
	SecretNamespace string `json:"secretNamespace,omitempty"`

	// SecretRef is the name of the Secret.
	SecretRef string `json:"secretRef,omitempty"`
}

// PersistenceConfig specifies options for persisting etcd data.
//
// +kubebuilder:validation:XValidation:message="field storageRequestSize is immutable once set",rule="!has(oldSelf.storageRequestSize) || has(self.storageRequestSize)"
type PersistenceConfig struct {
	// Type specifies the persistence mode.
	//
	// +kubebuilder:default="dynamic"
	Type PersistenceMode `json:"type,omitempty"`

	// StorageClassName is the name of the StorageClass to use for the PVC.
	// This field is only relevant in "dynamic" mode.
	//
	// +optional
	StorageClassName *string `json:"storageClassName,omitempty"`

	// StorageRequestSize is the requested size for the PVC.
	// This field is only relevant in "dynamic" mode.
	// It must be greater than zero.
	//
	// +kubebuilder:default="2G"
	// +kubebuilder:validation:XValidation:message="field is immutable",rule="self == oldSelf"
	// +kubebuilder:validation:XValidation:message="storageRequestSize must be greater than zero",rule="quantity(string(self)).isGreaterThan(quantity('0'))"
	// +optional
	StorageRequestSize *resource.Quantity `json:"storageRequestSize,omitempty"`
}

// ExposeConfig specifies options for exposing the API server.
type ExposeConfig struct {
	// Ingress specifies options for exposing the API server through an Ingress.
	//
	// +optional
	Ingress *IngressConfig `json:"ingress,omitempty"`

	// LoadBalancer specifies options for exposing the API server through a LoadBalancer service.
	//
	// +optional
	LoadBalancer *LoadBalancerConfig `json:"loadBalancer,omitempty"`

	// NodePort specifies options for exposing the API server through NodePort.
	//
	// +optional
	NodePort *NodePortConfig `json:"nodePort,omitempty"`

	// Annotations specifies annotations to add to the generated Service.
	//
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// IngressConfig specifies options for exposing the API server through an Ingress.
type IngressConfig struct {
	// Annotations specifies annotations to add to the Ingress.
	//
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// IngressClassName specifies the IngressClass to use for the Ingress.
	//
	// +optional
	IngressClassName string `json:"ingressClassName,omitempty"`
}

// LoadBalancerConfig specifies options for exposing the API server through a LoadBalancer service.
type LoadBalancerConfig struct {
	// ServerPort is the port on which the K3s server is exposed when type is LoadBalancer.
	// The default https 443 port is always allocated, since it's used by the internal components
	// to reach the server: if specified, the ServerPort is allocated as an additional port.
	// If 0 or negative, only the default https 443 port will be allocated.
	//
	// +optional
	ServerPort *int32 `json:"serverPort,omitempty"`

	// EtcdPort is the port on which the Etcd service is exposed when type is LoadBalancer.
	// If not specified, the default etcd 2379 port will be allocated.
	// If 0 or negative, the port will not be exposed.
	//
	// +optional
	EtcdPort *int32 `json:"etcdPort,omitempty"`

	// LoadBalancerClass specifies the class of the load-balancer implementation for the exposed Service.
	// If not specified, the host cluster's default load-balancer implementation is used.
	// Once set, Kubernetes does not allow the Service's loadBalancerClass to change while its type remains LoadBalancer.
	//
	// +optional
	// +k8s:immutable
	LoadBalancerClass *string `json:"loadBalancerClass,omitempty"`
}

// NodePortConfig specifies options for exposing the API server through NodePort.
type NodePortConfig struct {
	// ServerPort is the port on each node on which the K3s server is exposed when type is NodePort.
	// If not specified, a random port between 30000-32767 will be allocated.
	// If out of range, the port will not be exposed.
	//
	// +optional
	ServerPort *int32 `json:"serverPort,omitempty"`

	// EtcdPort is the port on each node on which the Etcd service is exposed when type is NodePort.
	// If not specified, a random port between 30000-32767 will be allocated.
	// If out of range, the port will not be exposed.
	//
	// +optional
	EtcdPort *int32 `json:"etcdPort,omitempty"`
}

// CustomCAs specifies the cert/key pairs for custom CA certificates.
type CustomCAs struct {
	// Enabled toggles this feature on or off.
	//
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`

	// Sources defines the sources for all required custom CA certificates.
	Sources CredentialSources `json:"sources"`
}

// CredentialSources lists all the required credentials, including both
// TLS key pairs and single signing keys.
type CredentialSources struct {
	// ServerCA specifies the server-ca cert/key pair.
	ServerCA CredentialSource `json:"serverCA"`

	// ClientCA specifies the client-ca cert/key pair.
	ClientCA CredentialSource `json:"clientCA"`

	// RequestHeaderCA specifies the request-header-ca cert/key pair.
	RequestHeaderCA CredentialSource `json:"requestHeaderCA"`

	// EtcdServerCA specifies the etcd-server-ca cert/key pair.
	EtcdServerCA CredentialSource `json:"etcdServerCA"`

	// EtcdPeerCA specifies the etcd-peer-ca cert/key pair.
	EtcdPeerCA CredentialSource `json:"etcdPeerCA"`

	// ServiceAccountToken specifies the service-account-token key.
	ServiceAccountToken CredentialSource `json:"serviceAccountToken"`
}

// CredentialSource defines where to get a credential from.
// It can represent either a TLS key pair or a single private key.
type CredentialSource struct {
	// The secret must contain specific keys based on the credential type:
	// - For TLS certificate pairs (e.g., ServerCA): `tls.crt` and `tls.key`.
	// - For the ServiceAccountToken signing key: `tls.key`.
	SecretName string `json:"secretName"`
}

// ClusterStatus reflects the observed state of a Cluster.
type ClusterStatus struct {
	// HostVersion is the Kubernetes version of the host node.
	//
	// +optional
	HostVersion string `json:"hostVersion,omitempty"`

	// ClusterCIDR is the CIDR range for pod IPs.
	//
	// +optional
	ClusterCIDR string `json:"clusterCIDR,omitempty"`

	// ServiceCIDR is the CIDR range for service IPs.
	//
	// +optional
	ServiceCIDR string `json:"serviceCIDR,omitempty"`

	// ClusterDNS is the IP address for the CoreDNS service.
	//
	// +optional
	ClusterDNS string `json:"clusterDNS,omitempty"`

	// TLSSANs specifies subject alternative names for the K3s server certificate.
	//
	// +optional
	TLSSANs []string `json:"tlsSANs,omitempty"`

	// PolicyName specifies the virtual cluster policy name bound to the virtual cluster.
	//
	// +optional
	PolicyName string `json:"policyName,omitempty"`

	// policy represents the status of the policy applied to this cluster.
	// This field is set by the VirtualClusterPolicy controller.
	//
	// +optional
	Policy *AppliedPolicy `json:"policy,omitempty"`

	// KubeletPort specefies the port used by k3k-kubelet in shared mode.
	//
	// +optional
	KubeletPort int `json:"kubeletPort,omitempty"`

	// Conditions are the individual conditions for the cluster set.
	//
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Phase is a high-level summary of the cluster's current lifecycle state.
	//
	// +kubebuilder:default=Unknown
	// +kubebuilder:validation:Enum=Pending;Provisioning;Ready;Restoring;Failed;Terminating;Unknown
	// +optional
	Phase ClusterPhase `json:"phase,omitempty"`

	// ActiveRestoreRef is the reference to the current active restoration object that is being restored.
	//
	// +optional
	ActiveRestoreRef *corev1.LocalObjectReference `json:"activeRestoreRef,omitempty"`
}

// AppliedPolicy defines the observed state of an applied policy.
type AppliedPolicy struct {
	// name is the name of the VirtualClusterPolicy currently applied to this cluster.
	//
	// +kubebuilder:validation:MinLength:=1
	// +required
	Name string `json:"name,omitempty"`

	// priorityClass is the priority class enforced by the active VirtualClusterPolicy.
	//
	// +optional
	PriorityClass *string `json:"priorityClass,omitempty"`

	// nodeSelector is a node selector enforced by the active VirtualClusterPolicy.
	//
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// serverAffinity is the affinity rules for server pods enforced by the active VirtualClusterPolicy.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	ServerAffinity *corev1.Affinity `json:"serverAffinity,omitempty"`

	// agentAffinity is the affinity rules for agent pods enforced by the active VirtualClusterPolicy.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	AgentAffinity *corev1.Affinity `json:"agentAffinity,omitempty"`

	// sync is the SyncConfig enforced by the active VirtualClusterPolicy.
	//
	// +optional
	Sync *SyncConfig `json:"sync,omitempty"`

	// RuntimeClassName specifies alternative runtime class for the
	// agent and server pods of the cluster in virtual or shared mode.
	//
	// +optional
	RuntimeClassName *string `json:"runtimeClassName,omitempty"`

	// PodSecurityContext specifies custom SecurityContext to be added
	// to the agent and server pods of the cluster in virtual or shared mode.
	//
	// +optional
	PodSecurityContext *corev1.PodSecurityContext `json:"podSecurityContext,omitempty"`

	// SecurityContext specifies custom container SecurityContext to be added
	// to the agent and server containers of the cluster in virtual or shared mode.
	//
	// +optional
	SecurityContext *corev1.SecurityContext `json:"securityContext,omitempty"`

	// HostUsers sets the user namespace for server and agent pods.
	// If set to true or not present, the pod will be run in the host user namespace.
	// When set to false, a new userns is created for the pod.
	// This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature.
	//
	// +optional
	HostUsers *bool `json:"hostUsers,omitempty"`

	// AllowedHostSchedulers is the list of host cluster schedulers that workloads can request
	// with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,
	// where the requested scheduler is set on the Pod synced to the host cluster.
	// Pods requesting a scheduler that is not in this list are not synced.
	// This list is only checked against the annotation and has nothing to do with the
	// Pod's spec.schedulerName field, which is still handled by the virtual cluster.
	//
	// +optional
	AllowedHostSchedulers []string `json:"allowedHostSchedulers,omitempty"`
}

// ClusterPhase is a high-level summary of the cluster's current lifecycle state.
type ClusterPhase string

const (
	ClusterPending      = ClusterPhase("Pending")
	ClusterProvisioning = ClusterPhase("Provisioning")
	ClusterReady        = ClusterPhase("Ready")
	ClusterFailed       = ClusterPhase("Failed")
	ClusterTerminating  = ClusterPhase("Terminating")
	ClusterUnknown      = ClusterPhase("Unknown")
	ClusterRestoring    = ClusterPhase("Restoring")
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true

// ClusterList is a list of Cluster resources.
type ClusterList struct {
	metav1.ListMeta `json:"metadata,omitempty"`
	metav1.TypeMeta `json:",inline"`

	Items []Cluster `json:"items"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:object:root=true
// +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
// +kubebuilder:printcolumn:JSONPath=".spec.allowedMode",name=Mode,type=string
// +kubebuilder:resource:scope=Cluster,shortName=vcp

// VirtualClusterPolicy allows defining common configurations and constraints
// for clusters within a clusterpolicy.
type VirtualClusterPolicy struct {
	metav1.ObjectMeta `json:"metadata"`
	metav1.TypeMeta   `json:",inline"`

	// Spec defines the desired state of the VirtualClusterPolicy.
	//
	// +kubebuilder:default={}
	Spec VirtualClusterPolicySpec `json:"spec"`

	// Status reflects the observed state of the VirtualClusterPolicy.
	//
	// +optional
	Status VirtualClusterPolicyStatus `json:"status"`
}

// VirtualClusterPolicySpec defines the desired state of a VirtualClusterPolicy.
type VirtualClusterPolicySpec struct {
	// Quota specifies the resource limits for clusters within a clusterpolicy.
	//
	// +optional
	Quota *corev1.ResourceQuotaSpec `json:"quota,omitempty"`

	// Limit specifies the LimitRange that will be applied to all pods within the VirtualClusterPolicy
	// to set defaults and constraints (min/max)
	//
	// +optional
	Limit *corev1.LimitRangeSpec `json:"limit,omitempty"`

	// DefaultNodeSelector specifies the node selector that applies to all clusters (server + agent) in the target Namespace.
	//
	// +optional
	DefaultNodeSelector map[string]string `json:"defaultNodeSelector,omitempty"`

	// DefaultPriorityClass specifies the priorityClassName applied to the clusters in the target Namespace.
	// When set, it overrides the priorityClass of the Cluster for server and agent pods and, in "shared" mode, for workloads.
	//
	// +optional
	DefaultPriorityClass string `json:"defaultPriorityClass,omitempty"`

	// DefaultServerAffinity specifies the affinity rules applied to server pods of all clusters in the target Namespace.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	DefaultServerAffinity *corev1.Affinity `json:"defaultServerAffinity,omitempty"`

	// DefaultAgentAffinity specifies the affinity rules applied to agent pods of all clusters in the target Namespace.
	// This includes both node affinity and pod affinity/anti-affinity rules.
	//
	// +optional
	DefaultAgentAffinity *corev1.Affinity `json:"defaultAgentAffinity,omitempty"`

	// AllowedMode specifies the allowed cluster provisioning mode.
	//
	// +kubebuilder:default=shared
	// +kubebuilder:validation:Enum=shared;virtual;hcp
	// +k8s:immutable
	// +optional
	AllowedMode ClusterMode `json:"allowedMode,omitempty"`

	// DisableNetworkPolicy indicates whether to disable the creation of a default network policy for cluster isolation.
	//
	// +optional
	DisableNetworkPolicy bool `json:"disableNetworkPolicy,omitempty"`

	// PodSecurityAdmissionLevel specifies the pod security admission level applied to the pods in the namespace.
	//
	// +kubebuilder:validation:Enum=privileged;baseline;restricted
	// +optional
	PodSecurityAdmissionLevel *PodSecurityAdmissionLevel `json:"podSecurityAdmissionLevel,omitempty"`

	// Sync specifies the resources types that will be synced from virtual cluster to host cluster.
	//
	// +kubebuilder:default={}
	// +optional
	Sync *SyncConfig `json:"sync,omitempty"`

	// RuntimeClassName specifies alternative runtime class for the
	// agent and server pods of the cluster.
	//
	// +optional
	RuntimeClassName *string `json:"runtimeClassName,omitempty"`

	// SecurityContext specifies custom SecurityContext to be added
	// to the agent and server pods of the cluster.
	//
	// +optional
	SecurityContext *corev1.SecurityContext `json:"securityContext,omitempty"`

	// HostUsers sets the user namespace for server and agent pods.
	// If set to true or not present, the pod will be run in the host user namespace.
	// When set to false, a new userns is created for the pod.
	// This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature.
	//
	// +optional
	HostUsers *bool `json:"hostUsers,omitempty"`

	// AllowedHostSchedulers is the list of host cluster schedulers that workloads can request
	// with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,
	// where the requested scheduler is set on the Pod synced to the host cluster.
	// Pods requesting a scheduler that is not in this list are not synced.
	// This list is only checked against the annotation and has nothing to do with the
	// Pod's spec.schedulerName field, which is still handled by the virtual cluster.
	//
	// +optional
	AllowedHostSchedulers []string `json:"allowedHostSchedulers,omitempty"`
}

// PodSecurityAdmissionLevel is the policy level applied to the pods in the namespace.
//
// Supported values: `privileged`, `baseline`, `restricted`.
type PodSecurityAdmissionLevel string

const (
	// PrivilegedPodSecurityAdmissionLevel allows all pods to be admitted.
	PrivilegedPodSecurityAdmissionLevel = PodSecurityAdmissionLevel("privileged")

	// BaselinePodSecurityAdmissionLevel enforces a baseline level of security restrictions.
	BaselinePodSecurityAdmissionLevel = PodSecurityAdmissionLevel("baseline")

	// RestrictedPodSecurityAdmissionLevel enforces stricter security restrictions.
	RestrictedPodSecurityAdmissionLevel = PodSecurityAdmissionLevel("restricted")
)

// VirtualClusterPolicyStatus reflects the observed state of a VirtualClusterPolicy.
type VirtualClusterPolicyStatus struct {
	// ObservedGeneration was the generation at the time the status was updated.
	//
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// LastUpdate is the timestamp when the status was last updated.
	//
	// +optional
	LastUpdate string `json:"lastUpdateTime,omitempty"`

	// Summary is a summary of the status.
	//
	// +optional
	Summary string `json:"summary,omitempty"`

	// Conditions are the individual conditions for the cluster set.
	//
	// +optional
	// +patchMergeKey=type
	// +patchStrategy=merge
	Conditions []metav1.Condition `json:"conditions,omitempty" patchStrategy:"merge" patchMergeKey:"type" protobuf:"bytes,1,rep,name=conditions"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true

// VirtualClusterPolicyList is a list of VirtualClusterPolicy resources.
type VirtualClusterPolicyList struct {
	metav1.ListMeta `json:"metadata,omitempty"`
	metav1.TypeMeta `json:",inline"`

	Items []VirtualClusterPolicy `json:"items"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:JSONPath=".status.filename",name="File Name",type="string"

type EtcdSnapshot struct {
	metav1.ObjectMeta `json:"metadata,omitempty"`
	metav1.TypeMeta   `json:",inline"`

	// +required
	Spec EtcdSnapshotSpec `json:"spec"`

	// +optional
	Status EtcdSnapshotStatus `json:"status,omitzero"`
}

// EtcdSnapshotSpec defines the desired state of an EtcdSnapshot.
type EtcdSnapshotSpec struct {
	// ClusterRef is a reference to the cluster where the snapshot will be taken.
	// This field is immutable.
	//
	// +k8s:immutable
	// +required
	ClusterRef *corev1.LocalObjectReference `json:"clusterRef"`

	// S3ConfigSecretRef defines the S3 configuration secret that contains all
	// S3 configuration. The configuration items are expected to match the following:
	// https://docs.k3s.io/cli/etcd-snapshot?_highlight=snapshot#s3-compatible-object-store-support
	//
	// This field is immutable to avoid inconsistencies after snapshot creation.
	//
	// Setting this will also cause k3s to create a local etcd snapshot on disk and then upload
	// it to S3. When the request is deleted, both the on-disk and S3 files will be deleted.
	//
	// +k8s:immutable
	// +optional
	S3ConfigSecretRef *corev1.SecretReference `json:"s3ConfigSecretRef,omitempty"`

	// Compress specifies if the snapshot should be compressed
	//
	// +kubebuilder:default=false
	// +k8s:immutable
	// +optional
	Compress bool `json:"compress"`
}

// EtcdSnapshotStatus reflects the observed state of an EtcdSnapshot.
type EtcdSnapshotStatus struct {
	// Filename is the name of the snapshot file created in
	// the virtual cluster
	//
	// +optional
	Filename string `json:"filename,omitempty"`

	// Conditions are the individual conditions for the snapshot.
	//
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true

// EtcdSnapshotList is a list of EtcdSnapshot resources.
type EtcdSnapshotList struct {
	metav1.ListMeta `json:"metadata,omitempty"`
	metav1.TypeMeta `json:",inline"`

	Items []EtcdSnapshot `json:"items"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="SUCCEEDED",type="string",JSONPath=`.status.conditions[?(@.type=='Succeeded')].status`
// +kubebuilder:printcolumn:name="REASON",type="string",JSONPath=`.status.conditions[?(@.type=='Succeeded')].reason`

type EtcdRestore struct {
	metav1.ObjectMeta `json:"metadata,omitempty"`
	metav1.TypeMeta   `json:",inline"`

	// +required
	Spec EtcdRestoreSpec `json:"spec"`

	// +optional
	Status EtcdRestoreStatus `json:"status,omitempty"`
}

// EtcdRestoreSpec defines the desired state of a EtcdRestore.
type EtcdRestoreSpec struct {
	// ClusterRef is a reference to the cluster where a snapshot will be restored.
	// This field is immutable.
	//
	// +k8s:immutable
	// +required
	ClusterRef *corev1.LocalObjectReference `json:"clusterRef"`

	// SnapshotRef is a reference to the EtcdSnapshot object that will be restored on the cluster.
	// This field is immutable.
	//
	// +k8s:immutable
	// +required
	SnapshotRef *corev1.LocalObjectReference `json:"snapshotRef"`
}

// EtcdRestoreStatus reflects the observed state of a EtcdRestore.
type EtcdRestoreStatus struct {
	// Conditions are the individual conditions for the EtcdRestore.
	//
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true

// EtcdRestoreList is a list of EtcdRestore resources.
type EtcdRestoreList struct {
	metav1.ListMeta `json:"metadata,omitempty"`
	metav1.TypeMeta `json:",inline"`

	Items []EtcdRestore `json:"items"`
}
