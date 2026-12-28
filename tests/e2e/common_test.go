package e2e_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/kubectl/pkg/scheme"
	"k8s.io/kubernetes/pkg/api/v1/pod"
	"sigs.k8s.io/controller-runtime/pkg/client"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/certs"
	"github.com/rancher/k3k/pkg/controller/cluster"
	"github.com/rancher/k3k/pkg/controller/kubeconfig"
	k3ksnapshot "github.com/rancher/k3k/pkg/controller/snapshot"
	fwclient "github.com/rancher/k3k/tests/framework/client"
	fwk3k "github.com/rancher/k3k/tests/framework/k3k"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type VirtualCluster struct {
	Cluster    *v1beta1.Cluster
	RestConfig *rest.Config
	Client     *kubernetes.Clientset
	CtrlClient client.Client
	Kubeconfig []byte
}

func NewVirtualCluster() *VirtualCluster { // By default, create an ephemeral cluster
	GinkgoHelper()

	return NewVirtualClusterWithType(v1beta1.EphemeralPersistenceMode)
}

func NewVirtualClusterWithType(persistenceType v1beta1.PersistenceMode) *VirtualCluster {
	GinkgoHelper()

	return NewVirtualClusterWithOpts(func(c *v1beta1.Cluster) {
		c.Spec.Persistence.Type = persistenceType
	})
}

// NewVirtualClusterWithOpts creates a Virtual Cluster in a new namespace, applying the given options to its spec
func NewVirtualClusterWithOpts(opts ...func(*v1beta1.Cluster)) *VirtualCluster {
	GinkgoHelper()

	namespace := fwk3k.CreateNamespace(k8s)

	cluster := NewCluster(namespace.Name, opts...)

	CreateCluster(cluster)

	client, restConfig, kubeconfig := NewVirtualK8sClientAndKubeconfig(cluster)

	By(fmt.Sprintf("Created virtual cluster %s/%s", cluster.Namespace, cluster.Name))

	return &VirtualCluster{
		Cluster:    cluster,
		RestConfig: restConfig,
		Client:     client,
		Kubeconfig: kubeconfig,
	}
}

// NewVirtualClusters will create multiple Virtual Clusters asynchronously
func NewVirtualClusters(n int) []*VirtualCluster {
	GinkgoHelper()

	var clusters []*VirtualCluster

	wg := sync.WaitGroup{}

	for range n {
		wg.Go(func() {
			defer GinkgoRecover()

			clusters = append(clusters, NewVirtualCluster())
		})
	}

	wg.Wait()

	return clusters
}

func NewCluster(namespace string, opts ...func(*v1beta1.Cluster)) *v1beta1.Cluster {
	c := &v1beta1.Cluster{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "cluster-",
			Namespace:    namespace,
		},
		Spec: v1beta1.ClusterSpec{
			TLSSANs: []string{hostIP},
			Expose:  newExposeConfig(),
			Persistence: v1beta1.PersistenceConfig{
				Type: v1beta1.EphemeralPersistenceMode,
			},
		},
	}

	for _, optFn := range opts {
		optFn(c)
	}

	return c
}

// newExposeConfig returns the ExposeConfig matching the expose type selected for the suite
func newExposeConfig() *v1beta1.ExposeConfig {
	if expose == exposeLoadBalancer {
		return &v1beta1.ExposeConfig{
			LoadBalancer: &v1beta1.LoadBalancerConfig{},
		}
	}

	return &v1beta1.ExposeConfig{
		NodePort: &v1beta1.NodePortConfig{},
	}
}

func CreateCluster(cluster *v1beta1.Cluster) {
	GinkgoHelper()

	By(fmt.Sprintf("Creating new virtual cluster in namespace %s", cluster.Namespace))

	ctx := context.Background()
	err := k8sClient.Create(ctx, cluster)
	Expect(err).To(Not(HaveOccurred()))

	waitForCluster(ctx, cluster)
}

func waitForCluster(ctx context.Context, cluster *v1beta1.Cluster) {
	expectedServers := int(*cluster.Spec.Servers)
	expectedAgents := int(*cluster.Spec.Agents)

	By(fmt.Sprintf("Waiting for cluster %s to be ready in namespace %s. Expected servers: %d. Expected agents: %d", cluster.Name, cluster.Namespace, expectedServers, expectedAgents))

	// track the Eventually status to log for changes
	prev := -1

	// check that the server Pod and the Kubelet are in Ready state
	Eventually(func() bool {
		podList, err := k8s.CoreV1().Pods(cluster.Namespace).List(ctx, metav1.ListOptions{})
		Expect(err).To(Not(HaveOccurred()))

		// all the servers and agents needs to be in a running phase
		var serversReady, agentsReady int

		for _, k3sPod := range podList.Items {
			_, cond := pod.GetPodCondition(&k3sPod.Status, corev1.PodReady)

			// pod not ready
			if cond == nil || cond.Status != corev1.ConditionTrue {
				continue
			}

			if k3sPod.Labels["role"] == "server" {
				serversReady++
			}

			if k3sPod.Labels["type"] == "agent" {
				agentsReady++
			}
		}

		if prev != (serversReady + agentsReady) {
			GinkgoLogr.Info("Waiting for pods to be Ready",
				"servers", serversReady, "agents", agentsReady,
				"name", cluster.Name, "namespace", cluster.Namespace,
				"time", time.Now().Format(time.DateTime),
			)
			prev = (serversReady + agentsReady)
		}

		// the server pods should equal the expected servers, but since in shared mode we also have the kubelet is fine to have more than one
		if (serversReady != expectedServers) || (agentsReady < expectedAgents) {
			return false
		}

		return true
	}).
		WithTimeout(time.Minute * 5).
		WithPolling(time.Second * 10).
		Should(BeTrue())

	By("Cluster is ready")
}

// NewVirtualK8sClient returns a Kubernetes ClientSet for the virtual cluster
func NewVirtualK8sClient(cluster *v1beta1.Cluster) *kubernetes.Clientset {
	virtualK8sClient, _ := NewVirtualK8sClientAndConfig(cluster)
	return virtualK8sClient
}

// NewVirtualCtrlClient returns a controller runtime Kubernetes client for the virtual cluster
func NewVirtualCtrlClient(restCfg *rest.Config, scheme *runtime.Scheme) client.Client {
	GinkgoHelper()

	if scheme == nil {
		scheme = fwclient.NewScheme()
	}

	ctrlClient, err := client.New(restCfg, client.Options{Scheme: scheme})
	Expect(err).To(Not(HaveOccurred()))

	return ctrlClient
}

// NewVirtualK8sClient returns a Kubernetes ClientSet for the virtual cluster
func NewVirtualK8sClientAndConfig(cluster *v1beta1.Cluster) (*kubernetes.Clientset, *rest.Config) {
	GinkgoHelper()

	virtualK8sClient, restcfg, _ := NewVirtualK8sClientAndKubeconfig(cluster)

	return virtualK8sClient, restcfg
}

// NewVirtualK8sClient returns a Kubernetes ClientSet for the virtual cluster
func NewVirtualK8sClientAndKubeconfig(cluster *v1beta1.Cluster) (*kubernetes.Clientset, *rest.Config, []byte) {
	GinkgoHelper()

	var (
		err    error
		config *clientcmdapi.Config
	)

	ctx := context.Background()

	Eventually(func() error {
		// the server URL depends on the TLS SANs in the status, so the latest Cluster is needed
		var currentCluster v1beta1.Cluster
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), &currentCluster); err != nil {
			return err
		}

		vKubeconfig := kubeconfig.New()
		kubeletAltName := fmt.Sprintf("k3k-%s-kubelet", cluster.Name)
		vKubeconfig.AltNames = certs.AddSANs([]string{hostIP, kubeletAltName})
		config, err = vKubeconfig.Generate(ctx, k8sClient, &currentCluster, hostIP)

		return err
	}).
		WithTimeout(time.Minute * 2).
		WithPolling(time.Second * 5).
		Should(BeNil())

	configData, err := clientcmd.Write(*config)
	Expect(err).To(Not(HaveOccurred()))

	restcfg, err := clientcmd.RESTConfigFromKubeConfig(configData)
	Expect(err).To(Not(HaveOccurred()))
	virtualK8sClient, err := kubernetes.NewForConfig(restcfg)
	Expect(err).To(Not(HaveOccurred()))

	return virtualK8sClient, restcfg, configData
}

func (c *VirtualCluster) NewNginxPod(namespace string) (*corev1.Pod, string) {
	GinkgoHelper()

	if namespace == "" {
		namespace = "default"
	}

	nginxPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "nginx-",
			Namespace:    namespace,
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:  "nginx",
				Image: "nginx:alpine",
			}},
		},
	}

	By("Creating Nginx Pod and waiting for it to be Ready")

	ctx := context.Background()

	var err error

	nginxPod, err = c.Client.CoreV1().Pods(nginxPod.Namespace).Create(ctx, nginxPod, metav1.CreateOptions{})
	Expect(err).To(Not(HaveOccurred()))

	// check that the nginx Pod is up and running in the virtual cluster
	Eventually(func(g Gomega) {
		nginxPod, err = c.Client.CoreV1().Pods(nginxPod.Namespace).Get(ctx, nginxPod.Name, metav1.GetOptions{})
		g.Expect(err).To(Not(HaveOccurred()))

		_, cond := pod.GetPodCondition(&nginxPod.Status, corev1.PodReady)
		g.Expect(cond).NotTo(BeNil())
		g.Expect(cond.Status).To(BeEquivalentTo(metav1.ConditionTrue))
	}).
		WithTimeout(2 * time.Minute).
		WithPolling(time.Second).
		Should(Succeed())

	By(fmt.Sprintf("Nginx Pod is running (%s/%s)", nginxPod.Namespace, nginxPod.Name))

	// only check the pod on the host cluster if the mode is shared mode.
	// hcp is agentless and BYO-node, so no host-side pod mirror exists.
	if c.Cluster.Spec.Mode != v1beta1.SharedClusterMode {
		return nginxPod, ""
	}

	var podIP string

	// check that the nginx Pod is up and running in the host cluster
	Eventually(func() bool {
		podList, err := k8s.CoreV1().Pods(c.Cluster.Namespace).List(ctx, metav1.ListOptions{})
		Expect(err).To(Not(HaveOccurred()))

		for _, pod := range podList.Items {
			resourceName := pod.Annotations[translate.ResourceNameAnnotation]
			resourceNamespace := pod.Annotations[translate.ResourceNamespaceAnnotation]

			if resourceName == nginxPod.Name && resourceNamespace == nginxPod.Namespace {
				podIP = pod.Status.PodIP

				GinkgoWriter.Printf(
					"pod=%s resource=%s/%s status=%s podIP=%s\n",
					pod.Name, resourceNamespace, resourceName, pod.Status.Phase, podIP,
				)

				return pod.Status.Phase == corev1.PodRunning && podIP != ""
			}
		}

		return false
	}).
		WithTimeout(time.Minute).
		WithPolling(time.Second * 5).
		Should(BeTrue())

	return nginxPod, podIP
}

// ExecCmd exec command on specific pod and wait the command's output.
func (c *VirtualCluster) ExecCmd(pod *corev1.Pod, command string) (string, string, error) {
	option := &corev1.PodExecOptions{
		Command: []string{"sh", "-c", command},
		Stdout:  true,
		Stderr:  true,
	}

	req := c.Client.CoreV1().RESTClient().Post().Resource("pods").Name(pod.Name).Namespace(pod.Namespace).SubResource("exec")
	req.VersionedParams(option, scheme.ParameterCodec)

	exec, err := remotecommand.NewSPDYExecutor(c.RestConfig, "POST", req.URL())
	if err != nil {
		return "", "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: stdout,
		Stderr: stderr,
	})

	return stdout.String(), stderr.String(), err
}

// PortForward forwards a random local port to the remotePort of the pod, returning the local port.
// The port forward is stopped when the spec ends.
func (c *VirtualCluster) PortForward(pod *corev1.Pod, remotePort int) uint16 {
	GinkgoHelper()

	req := c.Client.CoreV1().RESTClient().Post().Resource("pods").Name(pod.Name).Namespace(pod.Namespace).SubResource("portforward")

	transport, upgrader, err := spdy.RoundTripperFor(c.RestConfig)
	Expect(err).To(Not(HaveOccurred()))

	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())

	stopChan := make(chan struct{})
	readyChan := make(chan struct{})
	errChan := make(chan error, 1)

	fw, err := portforward.New(dialer, []string{fmt.Sprintf("0:%d", remotePort)}, stopChan, readyChan, GinkgoWriter, GinkgoWriter)
	Expect(err).To(Not(HaveOccurred()))

	go func() {
		errChan <- fw.ForwardPorts()
	}()

	DeferCleanup(func() {
		close(stopChan)
	})

	select {
	case <-readyChan:
	case err := <-errChan:
		Fail(fmt.Sprintf("port forward failed: %v", err))
	case <-time.After(time.Second * 30):
		Fail("timed out waiting for the port forward to be ready")
	}

	ports, err := fw.GetPorts()
	Expect(err).To(Not(HaveOccurred()))
	Expect(ports).To(HaveLen(1))

	return ports[0].Local
}

func restartServerPod(ctx context.Context, virtualCluster *VirtualCluster) {
	GinkgoHelper()

	serverPods := listServerPods(ctx, virtualCluster)

	Expect(len(serverPods)).To(Equal(1))
	serverPod := serverPods[0]

	GinkgoWriter.Printf("deleting pod %s/%s\n", serverPod.Namespace, serverPod.Name)

	err := k8s.CoreV1().Pods(virtualCluster.Cluster.Namespace).Delete(ctx, serverPod.Name, metav1.DeleteOptions{})
	Expect(err).To(Not(HaveOccurred()))

	By("Deleting server pod")

	// check that the server pods restarted
	Eventually(func(g Gomega) {
		serverPods := listServerPods(ctx, virtualCluster)

		g.Expect(serverPods).To(HaveLen(1))
		g.Expect(serverPods[0].DeletionTimestamp).To(Not(BeNil()))
	}).
		WithTimeout(time.Minute * 2).
		WithPolling(time.Second * 5).
		Should(Succeed())
}

func entrypointSecret(ctx context.Context, virtualCluster *VirtualCluster, role string) *corev1.Secret {
	entrypointName := "agent-entrypoint"
	if role == "server" {
		entrypointName = "server-entrypoint"
	}

	secret, err := k8s.CoreV1().Secrets(virtualCluster.Cluster.Namespace).Get(ctx, controller.SafeConcatNameWithPrefix(virtualCluster.Cluster.Name, entrypointName), metav1.GetOptions{})
	Expect(err).To(Not(HaveOccurred()))

	return secret
}

func listServerPods(ctx context.Context, virtualCluster *VirtualCluster) []corev1.Pod {
	labelSelector := "cluster=" + virtualCluster.Cluster.Name + ",role=server"

	serverPods, err := k8s.CoreV1().Pods(virtualCluster.Cluster.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labelSelector})
	Expect(err).To(Not(HaveOccurred()))

	return serverPods.Items
}

func listAgentPods(ctx context.Context, virtualCluster *VirtualCluster) []corev1.Pod {
	labelSelector := fmt.Sprintf("cluster=%s,type=agent,mode=%s", virtualCluster.Cluster.Name, virtualCluster.Cluster.Spec.Mode)

	agentPods, err := k8s.CoreV1().Pods(virtualCluster.Cluster.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labelSelector})
	Expect(err).To(Not(HaveOccurred()))

	return agentPods.Items
}

// getEnv will get an environment variable from a pod it will return empty string if not found
func getEnv(pod *corev1.Pod, envName string) (string, bool) {
	container := pod.Spec.Containers[0]
	for _, envVar := range container.Env {
		if envVar.Name == envName {
			return envVar.Value, true
		}
	}

	return "", false
}

// isArgFound will return true if the argument passed to the function is found in entrypoint data
func isArgFound(entrypointSecret *corev1.Secret, arg string) bool {
	return strings.Contains(string(entrypointSecret.Data["entrypoint.sh"]), arg)
}

func newS3ConfigSecret(name, namespace, endpoint string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		StringData: map[string]string{
			"etcd-s3-endpoint":           endpoint,
			"etcd-s3-access-key":         s3MockAccessKey,
			"etcd-s3-secret-key":         s3MockSecretKey,
			"etcd-s3-bucket":             s3MockBucket,
			"etcd-s3-folder":             s3MockFolder,
			"etcd-s3-region":             "us-east-1",
			"etcd-s3-bucket-lookup-type": "path",
			"etcd-s3-insecure":           "true",
			"etcd-s3-skip-ssl-verify":    "true",
		},
	}
}

func newSnapshot(name, namespace, s3ConfigSecretName string) *v1beta1.EtcdSnapshot {
	s := &v1beta1.EtcdSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "snapshot-",
			Namespace:    namespace,
		},
		Spec: v1beta1.EtcdSnapshotSpec{
			ClusterRef: &corev1.LocalObjectReference{
				Name: name,
			},
		},
	}

	if s3ConfigSecretName != "" {
		s.Spec.S3ConfigSecretRef = &corev1.SecretReference{
			Name:      s3ConfigSecretName,
			Namespace: namespace,
		}
	}

	By("Creating snapshot and waiting for it to be created")

	ctx := context.Background()

	err := k8sClient.Create(ctx, s)
	Expect(err).To(Not(HaveOccurred()))

	Eventually(func(g Gomega) {
		err := k8sClient.Get(ctx, client.ObjectKeyFromObject(s), s)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(s.Status.Filename).ToNot(BeEmpty())

		cond := meta.FindStatusCondition(s.Status.Conditions, k3ksnapshot.ConditionReady)
		g.Expect(cond).NotTo(BeNil())
		g.Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		g.Expect(cond.Reason).To(Equal(k3ksnapshot.SuccessfulCreateSnapshotReason))
		g.Expect(cond.Message).To(ContainSubstring(`Snapshot was created`))
	}).
		WithTimeout(time.Minute).
		WithPolling(time.Second).
		Should(Succeed())

	return s
}

func newRestore(namespace, clusterName, snapshotName string) *v1beta1.EtcdRestore {
	r := &v1beta1.EtcdRestore{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "etcd-restore-",
			Namespace:    namespace,
		},
		Spec: v1beta1.EtcdRestoreSpec{
			ClusterRef: &corev1.LocalObjectReference{
				Name: clusterName,
			},
			SnapshotRef: &corev1.LocalObjectReference{
				Name: snapshotName,
			},
		},
	}

	By("Creating Restore request and wait for it to completed")

	ctx := context.Background()

	var err error

	err = k8sClient.Create(ctx, r)
	Expect(err).To(Not(HaveOccurred()))

	Eventually(func(g Gomega) {
		err = k8sClient.Get(ctx, client.ObjectKeyFromObject(r), r)
		g.Expect(err).To(Not(HaveOccurred()))

		cond := meta.FindStatusCondition(r.Status.Conditions, cluster.RestoreSucceededCondition)
		g.Expect(cond).NotTo(BeNil())
		g.Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		g.Expect(cond.Reason).To(Equal(cluster.RestoreReasonCompleted))
	}).
		WithTimeout(time.Minute * 5).
		WithPolling(time.Second * 10).
		Should(Succeed())

	return r
}
