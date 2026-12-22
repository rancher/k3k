package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v4"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	cryptorand "crypto/rand"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlruntimeclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/cluster/mounts"
)

//go:embed templates/*
var templates embed.FS

const (
	// VirtualNodeMode is the agent mode where a cluster runs its own k3s agents.
	VirtualNodeMode          = "virtual"
	virtualNodeAgentName     = "agent"
	deploymentDetectedReason = "DeploymentDetected"
	reconcilingAction        = "Reconciling"

	k3sConfigDir           = "/opt/rancher/k3s/"
	entrypointDir          = "/opt/rancher/entrypoint/"
	entrypointTemplateName = "entrypoint.sh"
	templatesDir           = "templates"

	// entrypointHashAnnotation is set on the virtual agent pods with a hash of the entrypoint data.
	// This ensures agents will restart when entrypoint script changes.
	entrypointHashAnnotation = "k3k.io/entrypoint-hash"
)

const deprecationWarning = "Using Deployments for virtual mode agents is deprecated and will be replaced with StatefulSets"

// VirtualAgent runs a virtual cluster in virtual mode, where its workloads run on k3s
// agents dedicated to that cluster.
type VirtualAgent struct {
	*Config
	serviceIP        string
	token            string
	Image            string
	ImagePullPolicy  string
	ImageRegistry    string
	imagePullSecrets []string

	events.EventRecorder
}

type virtualAgentConfig struct {
	Server     string `yaml:"server"`
	Token      string `yaml:"token"`
	WithNodeID bool   `yaml:"with-node-id"`
}

// NewVirtualAgent returns a VirtualAgent for the cluster in config.
func NewVirtualAgent(config *Config, serviceIP, token, image, imagePullPolicy string, imagePullSecrets []string, eventRecorder events.EventRecorder) *VirtualAgent {
	return &VirtualAgent{
		Config:           config,
		serviceIP:        serviceIP,
		token:            token,
		Image:            image,
		ImagePullPolicy:  imagePullPolicy,
		imagePullSecrets: imagePullSecrets,
		EventRecorder:    eventRecorder,
	}
}

// Name returns the name shared by the agent's resources.
func (v *VirtualAgent) Name() string {
	return controller.SafeConcatNameWithPrefix(v.cluster.Name, virtualNodeAgentName)
}

// EnsureResources creates or updates every resource a virtual mode agent needs, and
// reports all the failures together.
func (v *VirtualAgent) EnsureResources(ctx context.Context) error {
	dep, err := v.deprecatedDeployment(ctx)
	if err != nil {
		return err
	}

	var allErrs error
	if dep != nil {
		allErrs = errors.Join(
			v.config(ctx, true),
			v.entrypoint(ctx),
			v.deployment(ctx),
		)
	} else {
		allErrs = errors.Join(
			v.config(ctx, false),
			v.entrypoint(ctx),
			v.nodePassword(ctx),
			v.headlessService(ctx),
			v.statefulset(ctx),
		)
	}

	if allErrs != nil {
		return fmt.Errorf("failed to ensure some resources: %w", allErrs)
	}

	return nil
}

func (v *VirtualAgent) deprecatedDeployment(ctx context.Context) (*appsv1.Deployment, error) {
	var dep appsv1.Deployment
	if err := v.client.Get(ctx, types.NamespacedName{Name: v.Name(), Namespace: v.cluster.Namespace}, &dep); err != nil {
		return nil, ctrlruntimeclient.IgnoreNotFound(err)
	}

	// emit warning event to users for deployment deprecation
	v.Eventf(v.cluster, &dep, corev1.EventTypeWarning, deploymentDetectedReason, reconcilingAction, deprecationWarning)

	return &dep, nil
}

func (v *VirtualAgent) ensureObject(ctx context.Context, obj ctrlruntimeclient.Object) error {
	return ensureObject(ctx, v.Config, obj)
}

func (v *VirtualAgent) config(ctx context.Context, withNodeID bool) error {
	config, err := virtualAgentData(v.serviceIP, v.token, withNodeID)
	if err != nil {
		return err
	}

	configSecret := &corev1.Secret{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Secret",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      configSecretName(v.cluster.Name),
			Namespace: v.cluster.Namespace,
		},
		Data: map[string][]byte{
			"config.yaml": config,
		},
	}

	return v.ensureObject(ctx, configSecret)
}

func (v *VirtualAgent) entrypoint(ctx context.Context) error {
	entrypoint, err := v.parseEntrypointTemplate()
	if err != nil {
		return err
	}

	entrypointSecret := &corev1.Secret{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Secret",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      entrypointSecretName(v.cluster.Name),
			Namespace: v.cluster.Namespace,
		},
		Data: map[string][]byte{
			"entrypoint.sh": entrypoint,
		},
	}

	return v.ensureObject(ctx, entrypointSecret)
}

func (v *VirtualAgent) parseEntrypointTemplate() ([]byte, error) {
	tmpl, err := templates.ReadFile(filepath.Join(templatesDir, entrypointTemplateName))
	if err != nil {
		return nil, err
	}

	tmplCmd, err := template.New("").Option("missingkey=error").Parse(string(tmpl))
	if err != nil {
		return nil, err
	}

	var runtimeClass string
	if v.cluster.Spec.RuntimeClassName != nil {
		runtimeClass = *v.cluster.Spec.RuntimeClassName
	}

	var output bytes.Buffer

	err = tmplCmd.Execute(&output, map[string]string{
		"AGENT_CONFIG":  filepath.Join(k3sConfigDir, "config.yaml"),
		"EXTRA_ARGS":    strings.Join(v.cluster.Spec.AgentArgs, " "),
		"RUNTIME_CLASS": runtimeClass,
	})
	if err != nil {
		return nil, err
	}

	return output.Bytes(), nil
}

func virtualAgentData(serviceIP, token string, withNodeID bool) ([]byte, error) {
	agentConfig := virtualAgentConfig{
		Server:     "https://" + serviceIP,
		Token:      token,
		WithNodeID: withNodeID,
	}

	return yaml.Marshal(agentConfig)
}

func (v *VirtualAgent) deployment(ctx context.Context) error {
	image := controller.K3SImage(v.cluster, v.Image)

	const name = "k3k-agent"

	selector := metav1.LabelSelector{
		MatchLabels: map[string]string{
			"cluster": v.cluster.Name,
			"type":    "agent",
			"mode":    "virtual",
		},
	}
	podSpec := v.podSpec(ctx, image, name)

	if len(v.cluster.Spec.SecretMounts) > 0 {
		vols, volMounts := mounts.BuildSecretsMountsVolumes(v.cluster.Spec.SecretMounts, "agent")

		podSpec.Volumes = append(podSpec.Volumes, vols...)

		podSpec.Containers[0].VolumeMounts = append(podSpec.Containers[0].VolumeMounts, volMounts...)
	}

	entrypointAnnotation, err := v.entrypointAnnotation(ctx)
	if err != nil {
		return err
	}

	deployment := &appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Deployment",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      v.Name(),
			Namespace: v.cluster.Namespace,
			Labels:    selector.MatchLabels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: v.cluster.Spec.Agents,
			Selector: &selector,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      selector.MatchLabels,
					Annotations: entrypointAnnotation,
				},
				Spec: podSpec,
			},
		},
	}

	return v.ensureObject(ctx, deployment)
}

func (v *VirtualAgent) headlessService(ctx context.Context) error {
	headlessService := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      v.Name(),
			Namespace: v.cluster.Namespace,
		},
		Spec: corev1.ServiceSpec{
			Type:      corev1.ServiceTypeClusterIP,
			ClusterIP: corev1.ClusterIPNone,
			Selector: map[string]string{
				"cluster": v.cluster.Name,
				"type":    "agent",
				"mode":    "virtual",
			},
			Ports: []corev1.ServicePort{
				{
					Name:       "k3s-kubelet-port",
					Protocol:   corev1.ProtocolTCP,
					Port:       10250,
					TargetPort: intstr.FromInt(10250),
				},
			},
		},
	}

	return v.ensureObject(ctx, headlessService)
}

func (v *VirtualAgent) statefulset(ctx context.Context) error {
	image := controller.K3SImage(v.cluster, v.Image)

	const name = "k3k-agent"

	selector := metav1.LabelSelector{
		MatchLabels: map[string]string{
			"cluster": v.cluster.Name,
			"type":    "agent",
			"mode":    "virtual",
		},
	}
	podSpec := v.podSpec(ctx, image, name)

	if len(v.cluster.Spec.SecretMounts) > 0 {
		vols, volMounts := mounts.BuildSecretsMountsVolumes(v.cluster.Spec.SecretMounts, "agent")

		podSpec.Volumes = append(podSpec.Volumes, vols...)

		podSpec.Containers[0].VolumeMounts = append(podSpec.Containers[0].VolumeMounts, volMounts...)
	}

	// adding node password mounts
	podSpec.Volumes = append(podSpec.Volumes, corev1.Volume{
		Name: "node-password",
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: controller.SafeConcatNameWithPrefix(v.cluster.Name, virtualNodeAgentName, "node", "password"),
			},
		},
	})

	podSpec.Containers[0].VolumeMounts = append(podSpec.Containers[0].VolumeMounts, corev1.VolumeMount{
		Name:      "node-password",
		MountPath: "/etc/rancher/node/",
	})

	entrypointAnnotation, err := v.entrypointAnnotation(ctx)
	if err != nil {
		return err
	}

	ss := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{
			Kind:       "StatefulSet",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      v.Name(),
			Namespace: v.cluster.Namespace,
			Labels:    selector.MatchLabels,
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas:            v.cluster.Spec.Agents,
			Selector:            &selector,
			PodManagementPolicy: appsv1.ParallelPodManagement,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      selector.MatchLabels,
					Annotations: entrypointAnnotation,
				},
				Spec: podSpec,
			},
		},
	}

	return v.ensureObject(ctx, ss)
}

func (v *VirtualAgent) podSpec(ctx context.Context, image, name string) corev1.PodSpec {
	log := ctrl.LoggerFrom(ctx)

	var limit corev1.ResourceList

	if v.ImageRegistry != "" {
		image = v.ImageRegistry + "/" + image
	}

	// Use the agent affinity from the policy status if it exists, otherwise fall back to the spec.
	agentAffinity := v.cluster.Spec.AgentAffinity
	if v.cluster.Status.Policy != nil && v.cluster.Status.Policy.AgentAffinity != nil {
		log.V(1).Info("Using agent affinity from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		agentAffinity = v.cluster.Status.Policy.AgentAffinity
	}

	// Use the node selector from the policy status if it exists, otherwise fall back to the spec.
	nodeSelector := v.cluster.Spec.NodeSelector
	if v.cluster.Status.Policy != nil && len(v.cluster.Status.Policy.NodeSelector) > 0 {
		log.V(1).Info("Using node selector from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		nodeSelector = v.cluster.Status.Policy.NodeSelector
	}

	podSpec := corev1.PodSpec{
		Affinity:          agentAffinity,
		NodeSelector:      nodeSelector,
		PriorityClassName: controller.PriorityClassName(v.cluster),
		Volumes: []corev1.Volume{
			{
				Name: "config",
				VolumeSource: corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: configSecretName(v.cluster.Name),
						Items: []corev1.KeyToPath{
							{
								Key:  "config.yaml",
								Path: "config.yaml",
							},
						},
					},
				},
			},
			{
				Name: "entrypoint",
				VolumeSource: corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: entrypointSecretName(v.cluster.Name),
						Items: []corev1.KeyToPath{
							{
								Key:  "entrypoint.sh",
								Path: "entrypoint.sh",
							},
						},
					},
				},
			},
			{
				Name: "run",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
			{
				Name: "varrun",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
			{
				Name: "varlibcni",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
			{
				Name: "varlog",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
			{
				Name: "varlibkubelet",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
			{
				Name: "varlibrancherk3s",
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{},
				},
			},
		},
		Containers: []corev1.Container{
			{
				Name:            name,
				Image:           image,
				ImagePullPolicy: corev1.PullPolicy(v.ImagePullPolicy),
				SecurityContext: &corev1.SecurityContext{
					Privileged: new(true),
				},
				Command: []string{
					"sh", filepath.Join(entrypointDir, "entrypoint.sh"),
				},
				Resources: corev1.ResourceRequirements{
					Limits: limit,
				},
				Env: []corev1.EnvVar{
					{
						Name: "POD_NAME",
						ValueFrom: &corev1.EnvVarSource{
							FieldRef: &corev1.ObjectFieldSelector{
								FieldPath: "metadata.name",
							},
						},
					},
				},
				VolumeMounts: []corev1.VolumeMount{
					{
						Name:      "config",
						MountPath: "/opt/rancher/k3s/",
						ReadOnly:  false,
					},
					{
						Name:      "entrypoint",
						MountPath: entrypointDir,
						ReadOnly:  true,
					},
					{
						Name:      "run",
						MountPath: "/run",
						ReadOnly:  false,
					},
					{
						Name:      "varrun",
						MountPath: "/var/run",
						ReadOnly:  false,
					},
					{
						Name:      "varlibcni",
						MountPath: "/var/lib/cni",
						ReadOnly:  false,
					},
					{
						Name:      "varlibkubelet",
						MountPath: "/var/lib/kubelet",
						ReadOnly:  false,
					},
					{
						Name:      "varlibrancherk3s",
						MountPath: "/var/lib/rancher/k3s",
						ReadOnly:  false,
					},
					{
						Name:      "varlog",
						MountPath: "/var/log",
						ReadOnly:  false,
					},
				},
			},
		},
	}

	podSpec.Containers[0].Env = append(podSpec.Containers[0].Env, v.cluster.Spec.AgentEnvs...)

	// specify resource limits if specified for the servers.
	if v.cluster.Spec.WorkerLimit != nil {
		podSpec.Containers[0].Resources = corev1.ResourceRequirements{
			Limits: v.cluster.Spec.WorkerLimit,
		}
	}

	// specifying WorkerResources will take precedence over WorkerLimits
	if v.cluster.Spec.WorkerResources != nil {
		// removing container previous limit
		podSpec.Containers[0].Resources = corev1.ResourceRequirements{}
		podSpec.Resources = v.cluster.Spec.WorkerResources
	}

	for _, imagePullSecret := range v.imagePullSecrets {
		podSpec.ImagePullSecrets = append(podSpec.ImagePullSecrets, corev1.LocalObjectReference{Name: imagePullSecret})
	}

	// pod security context
	podSecurityContext := v.cluster.Spec.PodSecurityContext
	if v.cluster.Status.Policy != nil && v.cluster.Status.Policy.PodSecurityContext != nil {
		log.V(1).Info("Using container pod securityContext configuration from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		podSecurityContext = v.cluster.Status.Policy.PodSecurityContext
	}

	podSpec.SecurityContext = podSecurityContext

	securityContext := v.cluster.Spec.SecurityContext
	if v.cluster.Status.Policy != nil && v.cluster.Status.Policy.SecurityContext != nil {
		log.V(1).Info("Using securityContext configuration from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		securityContext = v.cluster.Status.Policy.SecurityContext
	}

	if securityContext != nil {
		podSpec.Containers[0].SecurityContext = securityContext
	}

	runtimeClassName := v.cluster.Spec.RuntimeClassName
	if v.cluster.Status.Policy != nil && v.cluster.Status.Policy.RuntimeClassName != nil {
		log.V(1).Info("Using runtimeClassName from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		runtimeClassName = v.cluster.Status.Policy.RuntimeClassName
	}

	podSpec.RuntimeClassName = runtimeClassName

	hostUsers := v.cluster.Spec.HostUsers
	if v.cluster.Status.Policy != nil && v.cluster.Status.Policy.HostUsers != nil {
		log.V(1).Info("Using hostUsers from policy", "policyName", v.cluster.Status.PolicyName, "clusterName", v.cluster.Name)
		hostUsers = v.cluster.Status.Policy.HostUsers
	}

	podSpec.HostUsers = hostUsers

	if podSpec.RuntimeClassName != nil && strings.HasPrefix(*podSpec.RuntimeClassName, "kata") {
		mounts.AddKmsgMount(&podSpec)

		mounts.FilterEmptyDirVolumes(&podSpec)
	}

	return podSpec
}

func (v *VirtualAgent) nodePassword(ctx context.Context) error {
	password := make([]byte, 16)
	if _, err := cryptorand.Read(password); err != nil {
		return err
	}

	nodePasswordSecret := corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      controller.SafeConcatNameWithPrefix(v.cluster.Name, virtualNodeAgentName, "node", "password"),
			Namespace: v.cluster.Namespace,
		},
		Data: map[string][]byte{
			"password": []byte(hex.EncodeToString(password)),
		},
	}

	// calling create directly to avoid updates from ensureObject
	if err := controllerutil.SetControllerReference(v.cluster, &nodePasswordSecret, v.scheme); err != nil {
		return err
	}

	return ctrlruntimeclient.IgnoreAlreadyExists(v.client.Create(ctx, &nodePasswordSecret))
}

func (v *VirtualAgent) entrypointAnnotation(ctx context.Context) (map[string]string, error) {
	var entrypointSecret corev1.Secret

	nn := types.NamespacedName{
		Name:      entrypointSecretName(v.cluster.Name),
		Namespace: v.cluster.Namespace,
	}
	if err := v.client.Get(ctx, nn, &entrypointSecret); err != nil {
		return nil, err
	}

	hash := sha256.Sum256([]byte(entrypointSecret.Data["entrypoint.sh"]))

	return map[string]string{
		entrypointHashAnnotation: hex.EncodeToString(hash[:]),
	}, nil
}
