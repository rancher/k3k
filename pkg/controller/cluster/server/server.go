// Package server builds the host cluster resources that run a virtual cluster's k3s
// servers, and resolves the URL its clients connect to.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/cluster/mounts"
)

const (
	initConfigName   = "init-server-config"
	configName       = "server-config"
	serverName       = "server"
	k3sInitConfigDir = "/opt/rancher/k3s/init"
	k3sConfigDir     = "/opt/rancher/k3s/server"
	k3sRunDir        = "/run"
	k3sCNIDir        = "/var/lib/cni"
	k3sKubeletDir    = "/var/lib/kubelet"
	k3sDataDir       = "/var/lib/rancher/k3s"
	k3sEtcdDataDir   = "/var/lib/rancher/k3s/server/db/etcd"
	k3sSnapshotDir   = "/var/lib/rancher/k3s/server/db/snapshots"
	k3sManifestDir   = "/var/lib/rancher/k3s/server/manifests"
	k3sTLSDir        = "/var/lib/rancher/k3s/server/tls"
	k3sLogDir        = "/var/log"
	k3sLogFile       = k3sLogDir + "/k3s.log"
	k3sVarRunDir     = "/var/run"
	entrypointDir    = "/opt/rancher/entrypoint"
	entrypointName   = "entrypoint"

	// exposeSANsHashAnnotation is set on the server pods with a hash of the TLS SANs derived from the
	// expose configuration. k3s reads the tls-san only at startup, so a change of these SANs
	// (i.e. a LoadBalancer address being assigned or changed) needs to roll out the server pods.
	exposeSANsHashAnnotation = "k3k.io/expose-sans-hash"

	// entrypointHashAnnotation is set on the server pods with a hash of the entrypoint data.
	// This ensures servers will restart when entrypoint script changes.
	entrypointHashAnnotation = "k3k.io/entrypoint-hash"

	// livenessProbeCommand fails the probe once k3s logs that the etcd member of this server was
	// removed, so the container is restarted and k3s rejoins the cluster. It must not match the
	// "tombstone file has been detected ... to rejoin the cluster" message that k3s logs during the
	// rejoin itself, or the probe would restart the server in the middle of rejoining.
	livenessProbeCommand = `grep -q "removed from the cluster" ` + k3sLogFile + ` && exit 1 || exit 0`
)

// Server builds the Kubernetes resources that run the k3s servers of a virtual cluster.
type Server struct {
	cluster          *v1beta1.Cluster
	client           client.Client
	mode             string
	token            string
	image            string
	imagePullPolicy  string
	imagePullSecrets []string
}

// New returns a Server that builds resources for the given cluster.
func New(cluster *v1beta1.Cluster, client client.Client, token, image, imagePullPolicy string, imagePullSecrets []string) *Server {
	return &Server{
		cluster:          cluster,
		client:           client,
		token:            token,
		mode:             string(cluster.Spec.Mode),
		image:            image,
		imagePullPolicy:  imagePullPolicy,
		imagePullSecrets: imagePullSecrets,
	}
}

func (s *Server) podSpec(ctx context.Context, image, name string, persistent bool) corev1.PodSpec {
	log := ctrl.LoggerFrom(ctx)

	// Use the server affinity from the policy status if it exists, otherwise fall back to the spec.
	serverAffinity := s.cluster.Spec.ServerAffinity
	if s.cluster.Status.Policy != nil && s.cluster.Status.Policy.ServerAffinity != nil {
		log.V(1).Info("Using server affinity from policy", "policyName", s.cluster.Status.PolicyName, "clusterName", s.cluster.Name)
		serverAffinity = s.cluster.Status.Policy.ServerAffinity
	}

	if serverAffinity == nil {
		serverAffinity = defaultServerAffinity(s.cluster)
	}

	podSpec := corev1.PodSpec{
		Affinity:          serverAffinity,
		NodeSelector:      NodeSelector(s.cluster),
		PriorityClassName: controller.PriorityClassName(s.cluster),
		Volumes: []corev1.Volume{
			{
				Name: "init-config",
				Secret: &corev1.SecretVolumeSource{
					SecretName: configSecretName(s.cluster.Name, true),
					Items: []corev1.KeyToPath{
						{
							Key:  "config.yaml",
							Path: "config.yaml",
						},
					},
				},
			},
			{
				Name: "entrypoint",
				Secret: &corev1.SecretVolumeSource{
					SecretName: entrypointSecretName(s.cluster.Name),
					Items: []corev1.KeyToPath{
						{
							Key:  "entrypoint.sh",
							Path: "entrypoint.sh",
						},
					},
				},
			},
			{
				Name: "config",
				Secret: &corev1.SecretVolumeSource{
					SecretName: configSecretName(s.cluster.Name, false),
					Items: []corev1.KeyToPath{
						{
							Key:  "config.yaml",
							Path: "config.yaml",
						},
					},
				},
			},
			{
				Name:     "run",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			{
				Name:     "var-run",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			{
				Name:     "var-lib-cni",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			{
				Name:     "var-log",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
			{
				Name:     "var-lib-kubelet",
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		},
		Containers: []corev1.Container{
			{
				Name:            name,
				Image:           image,
				ImagePullPolicy: corev1.PullPolicy(s.imagePullPolicy),
				Env: []corev1.EnvVar{
					{
						Name: "POD_NAME",
						ValueFrom: &corev1.EnvVarSource{
							FieldRef: &corev1.ObjectFieldSelector{
								FieldPath: "metadata.name",
							},
						},
					},
					{
						Name: "POD_IP",
						ValueFrom: &corev1.EnvVarSource{
							FieldRef: &corev1.ObjectFieldSelector{
								FieldPath: "status.podIP",
							},
						},
					},
				},
				VolumeMounts: []corev1.VolumeMount{
					{
						Name:      "config",
						MountPath: k3sConfigDir,
						ReadOnly:  false,
					},
					{
						Name:      "init-config",
						MountPath: k3sInitConfigDir,
						ReadOnly:  false,
					},
					{
						Name:      "entrypoint",
						MountPath: entrypointDir,
						ReadOnly:  true,
					},
					{
						Name:      "run",
						MountPath: k3sRunDir,
						ReadOnly:  false,
					},
					{
						Name:      "var-run",
						MountPath: k3sVarRunDir,
						ReadOnly:  false,
					},
					{
						Name:      "var-lib-cni",
						MountPath: k3sCNIDir,
						ReadOnly:  false,
					},
					{
						Name:      "var-lib-kubelet",
						MountPath: k3sKubeletDir,
						ReadOnly:  false,
					},
					{
						Name:      "varlibrancherk3s",
						MountPath: k3sDataDir,
						ReadOnly:  false,
					},
					{
						Name:      "var-log",
						MountPath: k3sLogDir,
						ReadOnly:  false,
					},
				},
			},
		},
	}

	podSpec.Containers[0].Command = []string{
		"/bin/sh",
		filepath.Join(entrypointDir, "entrypoint.sh"),
	}

	if !persistent {
		podSpec.Volumes = append(podSpec.Volumes, corev1.Volume{
			Name:     "varlibrancherk3s",
			EmptyDir: &corev1.EmptyDirVolumeSource{},
		},
		)
	}

	// Adding readiness probes to statefulset
	podSpec.Containers[0].ReadinessProbe = &corev1.Probe{
		InitialDelaySeconds: 60,
		FailureThreshold:    5,
		TimeoutSeconds:      10,
		TCPSocket: &corev1.TCPSocketAction{
			Port: intstr.FromInt(6443),
		},
	}
	podSpec.Containers[0].LivenessProbe = &corev1.Probe{
		InitialDelaySeconds: 10,
		FailureThreshold:    3,
		PeriodSeconds:       3,
		Exec: &corev1.ExecAction{
			Command: []string{
				"sh",
				"-c",
				livenessProbeCommand,
			},
		},
	}

	// virtual mode runs an embedded kubelet inside the server pod and therefore
	// requires Privileged. shared and hcp modes are agentless (no kubelet) and
	// run unprivileged.
	if s.mode == string(v1beta1.VirtualClusterMode) {
		podSpec.Containers[0].SecurityContext = &corev1.SecurityContext{
			Privileged: new(true),
		}
	}

	s.applySecuritySettings(ctx, &podSpec)

	// specify resource limits if specified for the servers.
	if s.cluster.Spec.ServerLimit != nil {
		podSpec.Containers[0].Resources = corev1.ResourceRequirements{
			Limits: s.cluster.Spec.ServerLimit,
		}
	}

	// specifying ServerResources will take precedence over ServerLimits
	if s.cluster.Spec.ServerResources != nil {
		// removing container previous limit
		podSpec.Containers[0].Resources = corev1.ResourceRequirements{}
		podSpec.Resources = s.cluster.Spec.ServerResources
	}

	podSpec.Containers[0].Env = append(podSpec.Containers[0].Env, s.cluster.Spec.ServerEnvs...)

	// add image pull secrets
	for _, imagePullSecret := range s.imagePullSecrets {
		podSpec.ImagePullSecrets = append(podSpec.ImagePullSecrets, corev1.LocalObjectReference{Name: imagePullSecret})
	}

	if podSpec.RuntimeClassName != nil && strings.HasPrefix(*podSpec.RuntimeClassName, "kata") {
		mounts.AddKmsgMount(&podSpec)

		mounts.FilterEmptyDirVolumes(&podSpec)
	}

	return podSpec
}

func (s *Server) applySecuritySettings(ctx context.Context, podSpec *corev1.PodSpec) {
	log := ctrl.LoggerFrom(ctx)

	// pod security context
	podSecurityContext := s.cluster.Spec.PodSecurityContext
	if s.cluster.Status.Policy != nil && s.cluster.Status.Policy.PodSecurityContext != nil {
		log.V(1).Info("Using container pod securityContext configuration from policy", "policyName", s.cluster.Status.PolicyName, "clusterName", s.cluster.Name)
		podSecurityContext = s.cluster.Status.Policy.PodSecurityContext
	}

	podSpec.SecurityContext = podSecurityContext

	// container security context
	securityContext := s.cluster.Spec.SecurityContext
	if s.cluster.Status.Policy != nil && s.cluster.Status.Policy.SecurityContext != nil {
		log.V(1).Info("Using container securityContext configuration from policy", "policyName", s.cluster.Status.PolicyName, "clusterName", s.cluster.Name)
		securityContext = s.cluster.Status.Policy.SecurityContext
	}

	if securityContext != nil {
		podSpec.Containers[0].SecurityContext = securityContext
	}

	runtimeClassName := s.cluster.Spec.RuntimeClassName
	if s.cluster.Status.Policy != nil && s.cluster.Status.Policy.RuntimeClassName != nil {
		log.V(1).Info("Using runtimeClassName from policy", "policyName", s.cluster.Status.PolicyName, "clusterName", s.cluster.Name)
		runtimeClassName = s.cluster.Status.Policy.RuntimeClassName
	}

	podSpec.RuntimeClassName = runtimeClassName

	hostUsers := s.cluster.Spec.HostUsers
	if s.cluster.Status.Policy != nil && s.cluster.Status.Policy.HostUsers != nil {
		log.V(1).Info("Using hostUsers from policy", "policyName", s.cluster.Status.PolicyName, "clusterName", s.cluster.Name)
		hostUsers = s.cluster.Status.Policy.HostUsers
	}

	podSpec.HostUsers = hostUsers
}

// NodeSelector returns the node selector of the server pods: the one from the policy
// status if it exists, otherwise the one from the spec.
func NodeSelector(cluster *v1beta1.Cluster) map[string]string {
	if cluster.Status.Policy != nil && len(cluster.Status.Policy.NodeSelector) > 0 {
		return cluster.Status.Policy.NodeSelector
	}

	return cluster.Spec.NodeSelector
}

// defaultServerAffinity returns the affinity used when neither the cluster nor its policy
// set one: in HCP mode with more than one server it spreads the server pods across host
// nodes, otherwise it returns nil.
//
// In HCP mode the agents reach every server through the internal IP of the node it runs
// on, so servers sharing a node also share an address and cannot each get a tunnel. The
// anti-affinity is only preferred, so a host cluster with fewer nodes than servers can
// still schedule all of them.
func defaultServerAffinity(cluster *v1beta1.Cluster) *corev1.Affinity {
	if cluster.Spec.Mode != v1beta1.HCPClusterMode || cluster.Spec.Servers == nil || *cluster.Spec.Servers <= 1 {
		return nil
	}

	return &corev1.Affinity{
		PodAntiAffinity: &corev1.PodAntiAffinity{
			PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{{
				Weight: 100,
				PodAffinityTerm: corev1.PodAffinityTerm{
					TopologyKey: corev1.LabelHostname,
					LabelSelector: &metav1.LabelSelector{
						MatchLabels: map[string]string{
							"cluster": cluster.Name,
							"role":    "server",
						},
					},
				},
			}},
		},
	}
}

// StatefulServer returns the StatefulSet running the cluster's k3s servers, with storage
// matching the cluster's persistence mode. The exposeSANs are the TLS SANs derived from the
// expose configuration: their hash is added to the pods to restart them when they change.
func (s *Server) StatefulServer(ctx context.Context, exposeSANs []string) (*appsv1.StatefulSet, error) {
	var (
		replicas   int32
		pvClaim    corev1.PersistentVolumeClaim
		persistent bool
	)

	image := controller.K3SImage(s.cluster, s.image)
	name := controller.SafeConcatNameWithPrefix(s.cluster.Name, serverName)

	replicas = *s.cluster.Spec.Servers

	if s.cluster.Spec.Persistence.Type == v1beta1.DynamicPersistenceMode {
		persistent = true
		pvClaim = s.setupDynamicPersistence()

		if err := controllerutil.SetControllerReference(s.cluster, &pvClaim, s.client.Scheme()); err != nil {
			return nil, err
		}
	}

	var (
		volumes      []corev1.Volume
		volumeMounts []corev1.VolumeMount
	)

	if len(s.cluster.Spec.Addons) > 0 {
		addonsVols, addonsMounts, err := s.buildAddonsVolumes(ctx)
		if err != nil {
			return nil, err
		}

		volumes = append(volumes, addonsVols...)

		volumeMounts = append(volumeMounts, addonsMounts...)
	}

	if s.cluster.Spec.CustomCAs != nil && s.cluster.Spec.CustomCAs.Enabled {
		vols, mounts, err := s.buildCABundleVolumes(ctx)
		if err != nil {
			return nil, err
		}

		volumes = append(volumes, vols...)

		volumeMounts = append(volumeMounts, mounts...)
	}

	if len(s.cluster.Spec.SecretMounts) > 0 {
		vols, mounts := mounts.BuildSecretsMountsVolumes(s.cluster.Spec.SecretMounts, "server")

		volumes = append(volumes, vols...)

		volumeMounts = append(volumeMounts, mounts...)
	}

	selector := metav1.LabelSelector{
		MatchLabels: map[string]string{
			"cluster": s.cluster.Name,
			"role":    "server",
		},
	}

	podSpec := s.podSpec(ctx, image, name, persistent)
	podSpec.Volumes = append(podSpec.Volumes, volumes...)
	podSpec.Containers[0].VolumeMounts = append(podSpec.Containers[0].VolumeMounts, volumeMounts...)

	annotations, err := s.entrypointAnnotation(ctx)
	if err != nil {
		return nil, err
	}

	exposeSANsAnnotations := exposeSANsAnnotations(exposeSANs)
	for k, v := range exposeSANsAnnotations {
		annotations[k] = v
	}

	ss := &appsv1.StatefulSet{
		Kind:       "StatefulSet",
		APIVersion: "apps/v1",
		Name:       name,
		Namespace:  s.cluster.Namespace,
		Labels:     selector.MatchLabels,
		Spec: appsv1.StatefulSetSpec{
			Replicas:    &replicas,
			ServiceName: HeadlessServiceName(s.cluster.Name),
			Selector:    &selector,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      selector.MatchLabels,
					Annotations: annotations,
				},
				Spec: podSpec,
			},
		},
	}

	if s.cluster.Spec.Persistence.Type == v1beta1.DynamicPersistenceMode {
		ss.Spec.VolumeClaimTemplates = []corev1.PersistentVolumeClaim{pvClaim}
	}

	return ss, nil
}

// exposeSANsAnnotations returns the pod annotations holding the hash of the given SANs.
// No annotation is returned without SANs, to avoid restarting the servers of clusters that are not
// exposed through a LoadBalancer.
func exposeSANsAnnotations(exposeSANs []string) map[string]string {
	if len(exposeSANs) == 0 {
		return nil
	}

	sans := slices.Clone(exposeSANs)
	slices.Sort(sans)

	hash := sha256.Sum256([]byte(strings.Join(sans, ",")))

	return map[string]string{
		exposeSANsHashAnnotation: hex.EncodeToString(hash[:]),
	}
}

func (s *Server) entrypointAnnotation(ctx context.Context) (map[string]string, error) {
	var entrypointSecret corev1.Secret

	nn := types.NamespacedName{
		Name:      entrypointSecretName(s.cluster.Name),
		Namespace: s.cluster.Namespace,
	}
	if err := s.client.Get(ctx, nn, &entrypointSecret); err != nil {
		return nil, err
	}

	hash := sha256.Sum256([]byte(entrypointSecret.Data["entrypoint.sh"]))

	return map[string]string{
		entrypointHashAnnotation: hex.EncodeToString(hash[:]),
	}, nil
}

func (s *Server) setupDynamicPersistence() corev1.PersistentVolumeClaim {
	return corev1.PersistentVolumeClaim{
		Kind:       "PersistentVolumeClaim",
		APIVersion: "v1",
		Name:       "varlibrancherk3s",
		Namespace:  s.cluster.Namespace,
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: s.cluster.Spec.Persistence.StorageClassName,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					"storage": *s.cluster.Spec.Persistence.StorageRequestSize,
				},
			},
		},
	}
}

func (s *Server) buildCABundleVolumes(ctx context.Context) ([]corev1.Volume, []corev1.VolumeMount, error) {
	if s.cluster.Spec.CustomCAs == nil {
		return nil, nil, errors.New("customCAs not found")
	}

	customCerts := s.cluster.Spec.CustomCAs.Sources
	caCertMap := map[string]string{
		"server-ca":         customCerts.ServerCA.SecretName,
		"client-ca":         customCerts.ClientCA.SecretName,
		"request-header-ca": customCerts.RequestHeaderCA.SecretName,
		"etcd-peer-ca":      customCerts.EtcdPeerCA.SecretName,
		"etcd-server-ca":    customCerts.EtcdServerCA.SecretName,
		"service":           customCerts.ServiceAccountToken.SecretName,
	}

	var (
		volumes       []corev1.Volume
		mounts        []corev1.VolumeMount
		sortedCertIDs = sortedKeys(caCertMap)
	)

	for _, certName := range sortedCertIDs {
		var certSecret corev1.Secret

		secretName := string(caCertMap[certName])
		key := types.NamespacedName{Name: secretName, Namespace: s.cluster.Namespace}

		if err := s.client.Get(ctx, key, &certSecret); err != nil {
			return nil, nil, err
		}

		cert := certSecret.Data["tls.crt"]
		keyData := certSecret.Data["tls.key"]

		// Service account token secret is an exception (may not contain crt/key).
		if certName != "service" && (len(cert) == 0 || len(keyData) == 0) {
			return nil, nil, fmt.Errorf("cert or key is not found in secret %s", certName)
		}

		volumeName := certName + "-vol"

		vol, certMounts := mountCACert(volumeName, certName, secretName, "tls")
		volumes = append(volumes, *vol)
		mounts = append(mounts, certMounts...)
	}

	return volumes, mounts, nil
}

func mountCACert(volumeName, certName, secretName string, subPathMount string) (*corev1.Volume, []corev1.VolumeMount) {
	var (
		volume *corev1.Volume
		mounts []corev1.VolumeMount
	)

	// avoid re-adding secretName in case of combined secret
	volume = &corev1.Volume{
		Name:   volumeName,
		Secret: &corev1.SecretVolumeSource{SecretName: secretName},
	}

	etcdPrefix := ""

	mountFile := certName

	if strings.HasPrefix(certName, "etcd-") {
		etcdPrefix = "/etcd"
		mountFile = strings.TrimPrefix(certName, "etcd-")
	}

	for _, crtOrKey := range []string{"crt", "key"} {
		// skip adding cert mount for service account token
		if certName == "service" && crtOrKey == "crt" {
			continue
		}

		mounts = append(mounts, corev1.VolumeMount{
			Name:      volumeName,
			MountPath: filepath.Join(k3sTLSDir, etcdPrefix, mountFile) + "." + crtOrKey,
			SubPath:   subPathMount + "." + crtOrKey,
		})
	}

	return volume, mounts
}

func (s *Server) buildAddonsVolumes(ctx context.Context) ([]corev1.Volume, []corev1.VolumeMount, error) {
	var (
		volumes []corev1.Volume
		mounts  []corev1.VolumeMount
	)

	for _, addon := range s.cluster.Spec.Addons {
		namespace := s.cluster.Namespace
		if addon.SecretNamespace != "" {
			namespace = addon.SecretNamespace
		}

		nn := types.NamespacedName{
			Name:      addon.SecretRef,
			Namespace: namespace,
		}

		var addons corev1.Secret
		if err := s.client.Get(ctx, nn, &addons); err != nil {
			return nil, nil, err
		}

		// skip creating the addon secret if it already exists and in the same namespace as the cluster
		if namespace != s.cluster.Namespace {
			clusterAddons := corev1.Secret{
				Kind:       "Secret",
				APIVersion: "v1",
				Name:       addons.Name,
				Namespace:  s.cluster.Namespace,
				Data:       addons.Data,
			}

			_, err := controllerutil.CreateOrUpdate(ctx, s.client, &clusterAddons, func() error {
				return controllerutil.SetOwnerReference(s.cluster, &clusterAddons, s.client.Scheme())
			})
			if err != nil {
				return nil, nil, err
			}
		}

		name := "addon-" + addon.SecretRef
		volume := corev1.Volume{
			Name: name,
			Secret: &corev1.SecretVolumeSource{
				SecretName: addon.SecretRef,
			},
		}
		volumes = append(volumes, volume)

		volumeMount := corev1.VolumeMount{
			Name:      name,
			MountPath: filepath.Join(k3sManifestDir, addon.SecretRef),
			ReadOnly:  true,
		}
		mounts = append(mounts, volumeMount)
	}

	return volumes, mounts, nil
}

func sortedKeys(keyMap map[string]string) []string {
	keys := make([]string, 0, len(keyMap))

	for k := range keyMap {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	return keys
}
