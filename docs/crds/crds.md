# API Reference

## Packages
- [k3k.io/v1beta1](#k3kiov1beta1)


## k3k.io/v1beta1


### Resource Types
- [Cluster](#cluster)
- [ClusterList](#clusterlist)
- [EtcdRestore](#etcdrestore)
- [EtcdRestoreList](#etcdrestorelist)
- [EtcdSnapshot](#etcdsnapshot)
- [EtcdSnapshotList](#etcdsnapshotlist)
- [VirtualClusterPolicy](#virtualclusterpolicy)
- [VirtualClusterPolicyList](#virtualclusterpolicylist)



#### Addon



Addon specifies a Secret containing YAML to be deployed on cluster startup.



_Appears in:_
- [ClusterSpec](#clusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `secretNamespace` _string_ | SecretNamespace is the namespace of the Secret. It must be empty or the namespace of the Cluster. |  |  |
| `secretRef` _string_ | SecretRef is the name of the Secret. |  |  |


#### AppliedPolicy



AppliedPolicy defines the observed state of an applied policy.



_Appears in:_
- [ClusterStatus](#clusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | name is the name of the VirtualClusterPolicy currently applied to this cluster. |  | MinLength: 1 <br />Required: \{\} <br /> |
| `priorityClass` _string_ | priorityClass is the priority class enforced by the active VirtualClusterPolicy. |  | Optional: \{\} <br /> |
| `nodeSelector` _object (keys:string, values:string)_ | nodeSelector is a node selector enforced by the active VirtualClusterPolicy. |  | Optional: \{\} <br /> |
| `serverAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | serverAffinity is the affinity rules for server pods enforced by the active VirtualClusterPolicy.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `agentAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | agentAffinity is the affinity rules for agent pods enforced by the active VirtualClusterPolicy.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `sync` _[SyncConfig](#syncconfig)_ | sync is the SyncConfig enforced by the active VirtualClusterPolicy. |  | Optional: \{\} <br /> |
| `runtimeClassName` _string_ | RuntimeClassName specifies alternative runtime class for the<br />agent and server pods of the cluster in virtual or shared mode. |  | Optional: \{\} <br /> |
| `podSecurityContext` _[PodSecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#podsecuritycontext-v1-core)_ | PodSecurityContext specifies custom SecurityContext to be added<br />to the agent and server pods of the cluster in virtual or shared mode. |  | Optional: \{\} <br /> |
| `securityContext` _[SecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#securitycontext-v1-core)_ | SecurityContext specifies custom container SecurityContext to be added<br />to the agent and server containers of the cluster in virtual or shared mode. |  | Optional: \{\} <br /> |
| `hostUsers` _boolean_ | HostUsers sets the user namespace for server and agent pods.<br />If set to true or not present, the pod will be run in the host user namespace.<br />When set to false, a new userns is created for the pod.<br />This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature. |  | Optional: \{\} <br /> |
| `allowedHostSchedulers` _string array_ | AllowedHostSchedulers is the list of host cluster schedulers that workloads can request<br />with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,<br />where the requested scheduler is set on the Pod synced to the host cluster.<br />Pods requesting a scheduler that is not in this list are not synced.<br />This list is only checked against the annotation and has nothing to do with the<br />Pod's spec.schedulerName field, which is still handled by the virtual cluster. |  | Optional: \{\} <br /> |


#### Cluster



Cluster defines a virtual Kubernetes cluster managed by k3k.
It specifies the desired state of a virtual cluster, including version, node configuration, and networking.
k3k uses this to provision and manage these virtual clusters.



_Appears in:_
- [ClusterList](#clusterlist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `Cluster` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[ClusterSpec](#clusterspec)_ | Spec defines the desired state of the Cluster. | \{  \} | Optional: \{\} <br /> |
| `status` _[ClusterStatus](#clusterstatus)_ | Status reflects the observed state of the Cluster. | \{  \} | Optional: \{\} <br /> |


#### ClusterList



ClusterList is a list of Cluster resources.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `ClusterList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[Cluster](#cluster) array_ |  |  |  |


#### ClusterMode

_Underlying type:_ _string_

ClusterMode is the possible provisioning mode of a Cluster.

Supported values: `shared`, `virtual`, `hcp`.



_Appears in:_
- [ClusterSpec](#clusterspec)
- [VirtualClusterPolicySpec](#virtualclusterpolicyspec)



#### ClusterPhase

_Underlying type:_ _string_

ClusterPhase is a high-level summary of the cluster's current lifecycle state.



_Appears in:_
- [ClusterStatus](#clusterstatus)



#### ClusterSpec



ClusterSpec defines the desired state of a virtual Kubernetes cluster.



_Appears in:_
- [Cluster](#cluster)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `version` _string_ | Version is the K3s version to use for the virtual nodes.<br />It should follow the K3s versioning convention (e.g., v1.28.2-k3s1).<br />If not specified, the Kubernetes version of the host node will be used. |  | Optional: \{\} <br /> |
| `mode` _[ClusterMode](#clustermode)_ | Mode specifies the cluster provisioning mode. This field is immutable. | shared | Enum: [shared virtual hcp] <br />Optional: \{\} <br /> |
| `servers` _integer_ | Servers specifies the number of K3s pods to run in server (control plane) mode.<br />Must be at least 1. Defaults to 1. | 1 | Optional: \{\} <br /> |
| `agents` _integer_ | Agents specifies the number of K3s pods to run in agent (worker) mode.<br />Must be 0 or greater. Defaults to 0.<br />This field is ignored in "shared" and "hcp" modes. | 0 | Optional: \{\} <br /> |
| `clusterCIDR` _string_ | ClusterCIDR is the CIDR range for pod IPs.<br />Defaults to 10.42.0.0/16 in shared mode and 10.52.0.0/16 in virtual mode.<br />This field is immutable. |  | Optional: \{\} <br /> |
| `serviceCIDR` _string_ | ServiceCIDR is the CIDR range for service IPs.<br />Defaults to 10.43.0.0/16 in shared mode and 10.53.0.0/16 in virtual mode.<br />This field is immutable. |  | Optional: \{\} <br /> |
| `clusterDNS` _string_ | ClusterDNS is the IP address for the CoreDNS service.<br />Must be within the ServiceCIDR range. Defaults to 10.43.0.10.<br />This field is immutable. |  | Optional: \{\} <br /> |
| `persistence` _[PersistenceConfig](#persistenceconfig)_ | Persistence specifies options for persisting etcd data.<br />Defaults to dynamic persistence, which uses a PersistentVolumeClaim to provide data persistence.<br />A default StorageClass is required for dynamic persistence. |  | Optional: \{\} <br /> |
| `expose` _[ExposeConfig](#exposeconfig)_ | Expose specifies options for exposing the API server.<br />By default, it's only exposed as a ClusterIP. |  | Optional: \{\} <br /> |
| `nodeSelector` _object (keys:string, values:string)_ | NodeSelector specifies node labels to constrain where server/agent pods are scheduled.<br />In "shared" mode, this also applies to workloads. |  | Optional: \{\} <br /> |
| `priorityClass` _string_ | PriorityClass specifies the priorityClassName for server/agent pods.<br />In "shared" mode, this also applies to workloads. |  | Optional: \{\} <br /> |
| `tokenSecretRef` _[SecretReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#secretreference-v1-core)_ | TokenSecretRef is a Secret reference containing the token used by worker nodes to join the cluster.<br />The Secret must have a "token" field in its data, and be in the same namespace as the Cluster. |  | Optional: \{\} <br /> |
| `tlsSANs` _string array_ | TLSSANs specifies subject alternative names for the K3s server certificate. |  | Optional: \{\} <br /> |
| `serverArgs` _string array_ | ServerArgs specifies ordered key-value pairs for K3s server pods.<br />Example: ["--tls-san=example.com"] |  | Optional: \{\} <br /> |
| `agentArgs` _string array_ | AgentArgs specifies ordered key-value pairs for K3s agent pods.<br />Example: ["--node-name=my-agent-node"] |  | Optional: \{\} <br /> |
| `serverEnvs` _[EnvVar](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#envvar-v1-core) array_ | ServerEnvs specifies list of environment variables to set in the server pod. |  | Optional: \{\} <br /> |
| `agentEnvs` _[EnvVar](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#envvar-v1-core) array_ | AgentEnvs specifies list of environment variables to set in the agent pod. |  | Optional: \{\} <br /> |
| `addons` _[Addon](#addon) array_ | Addons specifies secrets containing raw YAML to deploy on cluster startup. |  | Optional: \{\} <br /> |
| `serverLimit` _[ResourceList](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#resourcelist-v1-core)_ | ServerLimit specifies resource limits for server nodes. |  | Optional: \{\} <br /> |
| `workerLimit` _[ResourceList](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#resourcelist-v1-core)_ | WorkerLimit specifies resource limits for agent nodes. |  | Optional: \{\} <br /> |
| `serverResources` _[ResourceRequirements](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#resourcerequirements-v1-core)_ | ServerResources specifies resources limits and requests for server nodes. |  | Optional: \{\} <br /> |
| `workerResources` _[ResourceRequirements](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#resourcerequirements-v1-core)_ | WorkerResources specifies resources limits and requests for worker nodes. |  | Optional: \{\} <br /> |
| `serverAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | ServerAffinity specifies the affinity rules for server pods.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `agentAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | AgentAffinity specifies the affinity rules for agent pods.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `mirrorHostNodes` _boolean_ | MirrorHostNodes controls whether node objects from the host cluster<br />are mirrored into the virtual cluster. |  | Optional: \{\} <br /> |
| `customCAs` _[CustomCAs](#customcas)_ | CustomCAs specifies the cert/key pairs for custom CA certificates. |  | Optional: \{\} <br /> |
| `sync` _[SyncConfig](#syncconfig)_ | Sync specifies the resources types that will be synced from virtual cluster to host cluster. | \{  \} | Optional: \{\} <br /> |
| `secretMounts` _[SecretMount](#secretmount) array_ | SecretMounts specifies a list of secrets to mount into server and agent pods.<br />Each entry defines a secret and its mount path within the pods. |  | Optional: \{\} <br /> |
| `podSecurityContext` _[PodSecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#podsecuritycontext-v1-core)_ | PodSecurityContext specifies custom PodSecurityContext to be added<br />to the agent and server pods of the cluster in virtual or shared mode. |  | Optional: \{\} <br /> |
| `securityContext` _[SecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#securitycontext-v1-core)_ | SecurityContext specifies custom container SecurityContext to be added<br />to the agent and server containers of the cluster in virtual or shared mode.<br />This option will override the SecurityContext set by default for virtual mode. |  | Optional: \{\} <br /> |
| `runtimeClassName` _string_ | RuntimeClassName specifies alternative runtime class for the<br />agent and server pods of the cluster in virtual or shared mode. |  | Optional: \{\} <br /> |
| `hostUsers` _boolean_ | HostUsers sets the user namespace for server and agent pods.<br />If set to true or not present, the pod will be run in the host user namespace.<br />When set to false, a new userns is created for the pod.<br />This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature. |  | Optional: \{\} <br /> |
| `allowedHostSchedulers` _string array_ | AllowedHostSchedulers is the list of host cluster schedulers that workloads can request<br />with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,<br />where the requested scheduler is set on the Pod synced to the host cluster.<br />Pods requesting a scheduler that is not in this list are not synced.<br />This list is only checked against the annotation and has nothing to do with the<br />Pod's spec.schedulerName field, which is still handled by the virtual cluster. |  | Optional: \{\} <br /> |


#### ClusterStatus



ClusterStatus reflects the observed state of a Cluster.



_Appears in:_
- [Cluster](#cluster)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `hostVersion` _string_ | HostVersion is the Kubernetes version of the host node. |  | Optional: \{\} <br /> |
| `clusterCIDR` _string_ | ClusterCIDR is the CIDR range for pod IPs. |  | Optional: \{\} <br /> |
| `serviceCIDR` _string_ | ServiceCIDR is the CIDR range for service IPs. |  | Optional: \{\} <br /> |
| `clusterDNS` _string_ | ClusterDNS is the IP address for the CoreDNS service. |  | Optional: \{\} <br /> |
| `tlsSANs` _string array_ | TLSSANs specifies subject alternative names for the K3s server certificate. |  | Optional: \{\} <br /> |
| `policyName` _string_ | PolicyName specifies the virtual cluster policy name bound to the virtual cluster. |  | Optional: \{\} <br /> |
| `policy` _[AppliedPolicy](#appliedpolicy)_ | policy represents the status of the policy applied to this cluster.<br />This field is set by the VirtualClusterPolicy controller. |  | Optional: \{\} <br /> |
| `kubeletPort` _integer_ | KubeletPort specefies the port used by k3k-kubelet in shared mode. |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#condition-v1-meta) array_ | Conditions are the individual conditions for the cluster set. |  | Optional: \{\} <br /> |
| `phase` _[ClusterPhase](#clusterphase)_ | Phase is a high-level summary of the cluster's current lifecycle state. | Unknown | Enum: [Pending Provisioning Ready Restoring Failed Terminating Unknown] <br />Optional: \{\} <br /> |
| `activeRestoreRef` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#localobjectreference-v1-core)_ | ActiveRestoreRef is the reference to the current active restoration object that is being restored. |  | Optional: \{\} <br /> |


#### ConfigMapSyncConfig



ConfigMapSyncConfig specifies the sync options for ConfigMaps.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | true | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### CredentialSource



CredentialSource defines where to get a credential from.
It can represent either a TLS key pair or a single private key.



_Appears in:_
- [CredentialSources](#credentialsources)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `secretName` _string_ | The secret must contain specific keys based on the credential type:<br />- For TLS certificate pairs (e.g., ServerCA): `tls.crt` and `tls.key`.<br />- For the ServiceAccountToken signing key: `tls.key`. |  |  |


#### CredentialSources



CredentialSources lists all the required credentials, including both
TLS key pairs and single signing keys.



_Appears in:_
- [CustomCAs](#customcas)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `serverCA` _[CredentialSource](#credentialsource)_ | ServerCA specifies the server-ca cert/key pair. |  |  |
| `clientCA` _[CredentialSource](#credentialsource)_ | ClientCA specifies the client-ca cert/key pair. |  |  |
| `requestHeaderCA` _[CredentialSource](#credentialsource)_ | RequestHeaderCA specifies the request-header-ca cert/key pair. |  |  |
| `etcdServerCA` _[CredentialSource](#credentialsource)_ | EtcdServerCA specifies the etcd-server-ca cert/key pair. |  |  |
| `etcdPeerCA` _[CredentialSource](#credentialsource)_ | EtcdPeerCA specifies the etcd-peer-ca cert/key pair. |  |  |
| `serviceAccountToken` _[CredentialSource](#credentialsource)_ | ServiceAccountToken specifies the service-account-token key. |  |  |


#### CustomCAs



CustomCAs specifies the cert/key pairs for custom CA certificates.



_Appears in:_
- [ClusterSpec](#clusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled toggles this feature on or off. | true |  |
| `sources` _[CredentialSources](#credentialsources)_ | Sources defines the sources for all required custom CA certificates. |  |  |


#### EndpointSliceSyncConfig



EndpointSliceSyncConfig specifies the sync options for EndpointSlices.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | false | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### EtcdRestore







_Appears in:_
- [EtcdRestoreList](#etcdrestorelist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `EtcdRestore` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[EtcdRestoreSpec](#etcdrestorespec)_ |  |  | Required: \{\} <br /> |
| `status` _[EtcdRestoreStatus](#etcdrestorestatus)_ |  |  | Optional: \{\} <br /> |


#### EtcdRestoreList



EtcdRestoreList is a list of EtcdRestore resources.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `EtcdRestoreList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[EtcdRestore](#etcdrestore) array_ |  |  |  |


#### EtcdRestoreSpec



EtcdRestoreSpec defines the desired state of a EtcdRestore.



_Appears in:_
- [EtcdRestore](#etcdrestore)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `clusterRef` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#localobjectreference-v1-core)_ | ClusterRef is a reference to the cluster where a snapshot will be restored.<br />This field is immutable. |  | Required: \{\} <br /> |
| `snapshotRef` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#localobjectreference-v1-core)_ | SnapshotRef is a reference to the EtcdSnapshot object that will be restored on the cluster.<br />This field is immutable. |  | Required: \{\} <br /> |


#### EtcdRestoreStatus



EtcdRestoreStatus reflects the observed state of a EtcdRestore.



_Appears in:_
- [EtcdRestore](#etcdrestore)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#condition-v1-meta) array_ | Conditions are the individual conditions for the EtcdRestore. |  | Optional: \{\} <br /> |


#### EtcdSnapshot







_Appears in:_
- [EtcdSnapshotList](#etcdsnapshotlist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `EtcdSnapshot` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[EtcdSnapshotSpec](#etcdsnapshotspec)_ |  |  | Required: \{\} <br /> |
| `status` _[EtcdSnapshotStatus](#etcdsnapshotstatus)_ |  |  | Optional: \{\} <br /> |


#### EtcdSnapshotList



EtcdSnapshotList is a list of EtcdSnapshot resources.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `EtcdSnapshotList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[EtcdSnapshot](#etcdsnapshot) array_ |  |  |  |


#### EtcdSnapshotSpec



EtcdSnapshotSpec defines the desired state of an EtcdSnapshot.



_Appears in:_
- [EtcdSnapshot](#etcdsnapshot)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `clusterRef` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#localobjectreference-v1-core)_ | ClusterRef is a reference to the cluster where the snapshot will be taken.<br />This field is immutable. |  | Required: \{\} <br /> |
| `s3ConfigSecretRef` _[SecretReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#secretreference-v1-core)_ | S3ConfigSecretRef defines the S3 configuration secret that contains all<br />S3 configuration. The configuration items are expected to match the following:<br />https://docs.k3s.io/cli/etcd-snapshot?_highlight=snapshot#s3-compatible-object-store-support<br />This field is immutable to avoid inconsistencies after snapshot creation.<br />Setting this will also cause k3s to create a local etcd snapshot on disk and then upload<br />it to S3. When the request is deleted, both the on-disk and S3 files will be deleted. |  | Optional: \{\} <br /> |
| `compress` _boolean_ | Compress specifies if the snapshot should be compressed | false | Optional: \{\} <br /> |


#### EtcdSnapshotStatus



EtcdSnapshotStatus reflects the observed state of an EtcdSnapshot.



_Appears in:_
- [EtcdSnapshot](#etcdsnapshot)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `filename` _string_ | Filename is the name of the snapshot file created in<br />the virtual cluster |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#condition-v1-meta) array_ | Conditions are the individual conditions for the snapshot. |  | Optional: \{\} <br /> |


#### ExposeConfig



ExposeConfig specifies options for exposing the API server.



_Appears in:_
- [ClusterSpec](#clusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `ingress` _[IngressConfig](#ingressconfig)_ | Ingress specifies options for exposing the API server through an Ingress. |  | Optional: \{\} <br /> |
| `loadBalancer` _[LoadBalancerConfig](#loadbalancerconfig)_ | LoadBalancer specifies options for exposing the API server through a LoadBalancer service. |  | Optional: \{\} <br /> |
| `nodePort` _[NodePortConfig](#nodeportconfig)_ | NodePort specifies options for exposing the API server through NodePort. |  | Optional: \{\} <br /> |
| `annotations` _object (keys:string, values:string)_ | Annotations specifies annotations to add to the generated Service. |  | Optional: \{\} <br /> |


#### IngressConfig



IngressConfig specifies options for exposing the API server through an Ingress.



_Appears in:_
- [ExposeConfig](#exposeconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `annotations` _object (keys:string, values:string)_ | Annotations specifies annotations to add to the Ingress. |  | Optional: \{\} <br /> |
| `ingressClassName` _string_ | IngressClassName specifies the IngressClass to use for the Ingress. |  | Optional: \{\} <br /> |


#### IngressSyncConfig



IngressSyncConfig specifies the sync options for Ingresses.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | false | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `disableTLSSecretTranslation` _boolean_ | DisableTLSSecretTranslation is an on/off switch for translating TLS secrets<br />from virtual cluster to host cluster | false | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### LoadBalancerConfig



LoadBalancerConfig specifies options for exposing the API server through a LoadBalancer service.



_Appears in:_
- [ExposeConfig](#exposeconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `serverPort` _integer_ | ServerPort is the port on which the K3s server is exposed when type is LoadBalancer.<br />The default https 443 port is always allocated, since it's used by the internal components<br />to reach the server: if specified, the ServerPort is allocated as an additional port.<br />If 0 or negative, only the default https 443 port will be allocated. |  | Optional: \{\} <br /> |
| `etcdPort` _integer_ | EtcdPort is the port on which the Etcd service is exposed when type is LoadBalancer.<br />If not specified, the default etcd 2379 port will be allocated.<br />If 0 or negative, the port will not be exposed. |  | Optional: \{\} <br /> |
| `loadBalancerClass` _string_ | LoadBalancerClass specifies the class of the load-balancer implementation for the exposed Service.<br />If not specified, the host cluster's default load-balancer implementation is used.<br />Once set, Kubernetes does not allow the Service's loadBalancerClass to change while its type remains LoadBalancer. |  | Optional: \{\} <br /> |


#### NodePortConfig



NodePortConfig specifies options for exposing the API server through NodePort.



_Appears in:_
- [ExposeConfig](#exposeconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `serverPort` _integer_ | ServerPort is the port on each node on which the K3s server is exposed when type is NodePort.<br />If not specified, a random port between 30000-32767 will be allocated.<br />If out of range, the port will not be exposed. |  | Optional: \{\} <br /> |
| `etcdPort` _integer_ | EtcdPort is the port on each node on which the Etcd service is exposed when type is NodePort.<br />If not specified, a random port between 30000-32767 will be allocated.<br />If out of range, the port will not be exposed. |  | Optional: \{\} <br /> |


#### PersistenceConfig



PersistenceConfig specifies options for persisting etcd data.



_Appears in:_
- [ClusterSpec](#clusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `type` _[PersistenceMode](#persistencemode)_ | Type specifies the persistence mode. | dynamic |  |
| `storageClassName` _string_ | StorageClassName is the name of the StorageClass to use for the PVC.<br />This field is only relevant in "dynamic" mode. |  | Optional: \{\} <br /> |
| `storageRequestSize` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#quantity-resource-api)_ | StorageRequestSize is the requested size for the PVC.<br />This field is only relevant in "dynamic" mode.<br />It must be greater than zero. | 2G | Optional: \{\} <br /> |


#### PersistenceMode

_Underlying type:_ _string_

PersistenceMode is the storage mode of a Cluster.



_Appears in:_
- [PersistenceConfig](#persistenceconfig)



#### PersistentVolumeClaimSyncConfig



PersistentVolumeClaimSyncConfig specifies the sync options for PersistentVolumeClaims.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | true | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### PodSecurityAdmissionLevel

_Underlying type:_ _string_

PodSecurityAdmissionLevel is the policy level applied to the pods in the namespace.

Supported values: `privileged`, `baseline`, `restricted`.



_Appears in:_
- [VirtualClusterPolicySpec](#virtualclusterpolicyspec)



#### PriorityClassSyncConfig



PriorityClassSyncConfig specifies the sync options for PriorityClasses.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | false | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### SecretMount



SecretMount defines a secret to be mounted into server or agent pods,
allowing for custom configurations, certificates, or other sensitive data.



_Appears in:_
- [ClusterSpec](#clusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `secretName` _string_ | secretName is the name of the secret in the pod's namespace to use.<br />More info: https://kubernetes.io/docs/concepts/storage/volumes#secret |  | Optional: \{\} <br /> |
| `items` _[KeyToPath](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#keytopath-v1-core) array_ | items If unspecified, each key-value pair in the Data field of the referenced<br />Secret will be projected into the volume as a file whose name is the<br />key and content is the value. If specified, the listed keys will be<br />projected into the specified paths, and unlisted keys will not be<br />present. If a key is specified which is not present in the Secret,<br />the volume setup will error unless it is marked optional. Paths must be<br />relative and may not contain the '..' path or start with '..'. |  | Optional: \{\} <br /> |
| `defaultMode` _integer_ | defaultMode is Optional: mode bits used to set permissions on created files by default.<br />Must be an octal value between 0000 and 0777 or a decimal value between 0 and 511.<br />YAML accepts both octal and decimal values, JSON requires decimal values<br />for mode bits. Defaults to 0644.<br />Directories within the path are not affected by this setting.<br />This might be in conflict with other options that affect the file<br />mode, like fsGroup, and the result can be other mode bits set. |  | Optional: \{\} <br /> |
| `optional` _boolean_ | optional field specify whether the Secret or its keys must be defined |  | Optional: \{\} <br /> |
| `defaultUser` _integer_ | defaultUser is Optional: The owner UID of the created files by default.<br />The defaultUser field is only used as a fallback when the item-level user field is unset.<br />(Alpha) This field requires the AtomicWriteVolumeUserFields feature gate to be enabled. |  | Optional: \{\} <br /> |
| `name` _string_ | Name is the name of the secret mount volume that will be used<br />as the name of volume and volume mount for the server or agent pod<br />if empty then the secret name will be used instead. |  | MaxLength: 63 <br />MinLength: 1 <br />Pattern: `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$` <br />Optional: \{\} <br /> |
| `mountPath` _string_ | MountPath is the path within server and agent pods where the<br />secret contents will be mounted. |  | Optional: \{\} <br /> |
| `subPath` _string_ | SubPath is an optional path within the secret to mount instead of the root.<br />When specified, only the specified key from the secret will be mounted as a file<br />at MountPath, keeping the parent directory writable. |  | Optional: \{\} <br /> |
| `role` _string_ | Role is the type of the k3k pod that will be used to mount the secret. |  | Enum: [server agent all] <br />Optional: \{\} <br /> |


#### SecretSyncConfig



SecretSyncConfig specifies the sync options for Secrets.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | true | Optional: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### ServiceSyncConfig



ServiceSyncConfig specifies the sync options for Services.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | true | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### StorageClassSyncConfig



StorageClassSyncConfig specifies the sync options for StorageClasses.



_Appears in:_
- [SyncConfig](#syncconfig)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled is an on/off switch for syncing resources. | false | Required: \{\} <br /> |
| `selector` _object (keys:string, values:string)_ | Selector specifies set of labels of the resources that will be synced, if empty<br />then all resources of the given type will be synced.<br />Deprecated: use LabelSelector instead. |  | Optional: \{\} <br /> |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#labelselector-v1-meta)_ | LabelSelector is a set-based label selector of the resources that will be synced.<br />It is combined with Selector, and resources must match both to be synced.<br />If empty then all resources of the given type will be synced. |  | Optional: \{\} <br /> |
| `skipFinalizer` _boolean_ | SkipFinalizer is an on/off switch for allowing best effort<br />deletion of synced resource, if allowed then the controller will<br />skip adding finalizer on the virtual resource and rely on best effort<br />deletion of the synced resources. |  | Optional: \{\} <br /> |


#### SyncConfig



SyncConfig will contain the resources that should be synced from virtual cluster to host cluster.



_Appears in:_
- [AppliedPolicy](#appliedpolicy)
- [ClusterSpec](#clusterspec)
- [VirtualClusterPolicySpec](#virtualclusterpolicyspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `services` _[ServiceSyncConfig](#servicesyncconfig)_ | Services resources sync configuration. | \{ enabled:true \} | Optional: \{\} <br /> |
| `endpointSlices` _[EndpointSliceSyncConfig](#endpointslicesyncconfig)_ | EndpointSlices resources sync configuration. | \{ enabled:false \} | Optional: \{\} <br /> |
| `configMaps` _[ConfigMapSyncConfig](#configmapsyncconfig)_ | ConfigMaps resources sync configuration. | \{ enabled:true \} | Optional: \{\} <br /> |
| `secrets` _[SecretSyncConfig](#secretsyncconfig)_ | Secrets resources sync configuration. | \{ enabled:true \} | Optional: \{\} <br /> |
| `ingresses` _[IngressSyncConfig](#ingresssyncconfig)_ | Ingresses resources sync configuration. | \{ enabled:false \} | Optional: \{\} <br /> |
| `persistentVolumeClaims` _[PersistentVolumeClaimSyncConfig](#persistentvolumeclaimsyncconfig)_ | PersistentVolumeClaims resources sync configuration. | \{ enabled:true \} | Optional: \{\} <br /> |
| `priorityClasses` _[PriorityClassSyncConfig](#priorityclasssyncconfig)_ | PriorityClasses resources sync configuration. | \{ enabled:false \} | Optional: \{\} <br /> |
| `storageClasses` _[StorageClassSyncConfig](#storageclasssyncconfig)_ | StorageClasses resources sync configuration. | \{ enabled:false \} | Optional: \{\} <br /> |


#### VirtualClusterPolicy



VirtualClusterPolicy allows defining common configurations and constraints
for clusters within a clusterpolicy.



_Appears in:_
- [VirtualClusterPolicyList](#virtualclusterpolicylist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `VirtualClusterPolicy` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[VirtualClusterPolicySpec](#virtualclusterpolicyspec)_ | Spec defines the desired state of the VirtualClusterPolicy. | \{  \} |  |
| `status` _[VirtualClusterPolicyStatus](#virtualclusterpolicystatus)_ | Status reflects the observed state of the VirtualClusterPolicy. |  | Optional: \{\} <br /> |


#### VirtualClusterPolicyList



VirtualClusterPolicyList is a list of VirtualClusterPolicy resources.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `k3k.io/v1beta1` | | |
| `kind` _string_ | `VirtualClusterPolicyList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[VirtualClusterPolicy](#virtualclusterpolicy) array_ |  |  |  |


#### VirtualClusterPolicySpec



VirtualClusterPolicySpec defines the desired state of a VirtualClusterPolicy.



_Appears in:_
- [VirtualClusterPolicy](#virtualclusterpolicy)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `quota` _[ResourceQuotaSpec](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#resourcequotaspec-v1-core)_ | Quota specifies the resource limits for clusters within a clusterpolicy. |  | Optional: \{\} <br /> |
| `limit` _[LimitRangeSpec](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#limitrangespec-v1-core)_ | Limit specifies the LimitRange that will be applied to all pods within the VirtualClusterPolicy<br />to set defaults and constraints (min/max) |  | Optional: \{\} <br /> |
| `defaultNodeSelector` _object (keys:string, values:string)_ | DefaultNodeSelector specifies the node selector that applies to all clusters (server + agent) in the target Namespace. |  | Optional: \{\} <br /> |
| `defaultPriorityClass` _string_ | DefaultPriorityClass specifies the priorityClassName applied to the clusters in the target Namespace.<br />When set, it overrides the priorityClass of the Cluster for server and agent pods and, in "shared" mode, for workloads. |  | Optional: \{\} <br /> |
| `defaultServerAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | DefaultServerAffinity specifies the affinity rules applied to server pods of all clusters in the target Namespace.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `defaultAgentAffinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#affinity-v1-core)_ | DefaultAgentAffinity specifies the affinity rules applied to agent pods of all clusters in the target Namespace.<br />This includes both node affinity and pod affinity/anti-affinity rules. |  | Optional: \{\} <br /> |
| `allowedMode` _[ClusterMode](#clustermode)_ | AllowedMode specifies the allowed cluster provisioning mode. | shared | Enum: [shared virtual hcp] <br />Optional: \{\} <br /> |
| `disableNetworkPolicy` _boolean_ | DisableNetworkPolicy indicates whether to disable the creation of a default network policy for cluster isolation. |  | Optional: \{\} <br /> |
| `podSecurityAdmissionLevel` _[PodSecurityAdmissionLevel](#podsecurityadmissionlevel)_ | PodSecurityAdmissionLevel specifies the pod security admission level applied to the pods in the namespace. |  | Enum: [privileged baseline restricted] <br />Optional: \{\} <br /> |
| `sync` _[SyncConfig](#syncconfig)_ | Sync specifies the resources types that will be synced from virtual cluster to host cluster. | \{  \} | Optional: \{\} <br /> |
| `runtimeClassName` _string_ | RuntimeClassName specifies alternative runtime class for the<br />agent and server pods of the cluster. |  | Optional: \{\} <br /> |
| `securityContext` _[SecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#securitycontext-v1-core)_ | SecurityContext specifies custom SecurityContext to be added<br />to the agent and server pods of the cluster. |  | Optional: \{\} <br /> |
| `hostUsers` _boolean_ | HostUsers sets the user namespace for server and agent pods.<br />If set to true or not present, the pod will be run in the host user namespace.<br />When set to false, a new userns is created for the pod.<br />This field is alpha-level and is only honored by servers that enable the UserNamespacesSupport feature. |  | Optional: \{\} <br /> |
| `allowedHostSchedulers` _string array_ | AllowedHostSchedulers is the list of host cluster schedulers that workloads can request<br />with the "k3k.io/host-scheduler-name" annotation. It only applies to shared mode,<br />where the requested scheduler is set on the Pod synced to the host cluster.<br />Pods requesting a scheduler that is not in this list are not synced.<br />This list is only checked against the annotation and has nothing to do with the<br />Pod's spec.schedulerName field, which is still handled by the virtual cluster. |  | Optional: \{\} <br /> |


#### VirtualClusterPolicyStatus



VirtualClusterPolicyStatus reflects the observed state of a VirtualClusterPolicy.



_Appears in:_
- [VirtualClusterPolicy](#virtualclusterpolicy)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `observedGeneration` _integer_ | ObservedGeneration was the generation at the time the status was updated. |  | Optional: \{\} <br /> |
| `lastUpdateTime` _string_ | LastUpdate is the timestamp when the status was last updated. |  | Optional: \{\} <br /> |
| `summary` _string_ | Summary is a summary of the status. |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.31/#condition-v1-meta) array_ | Conditions are the individual conditions for the cluster set. |  | Optional: \{\} <br /> |


