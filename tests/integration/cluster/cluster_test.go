package cluster_test

import (
	"context"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	k3kcontroller "github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/cluster/server"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Cluster Controller", Label("controller"), Label("Cluster"), func() {
	Context("creating a Cluster", func() {
		var (
			namespace string
			ctx       context.Context
		)

		BeforeEach(func() {
			ctx = context.Background()

			createdNS := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "ns-"}}
			err := k8sClient.Create(context.Background(), createdNS)
			Expect(err).To(Not(HaveOccurred()))

			namespace = createdNS.Name
		})

		When("creating a Cluster", func() {
			It("will be created with some defaults", func() {
				cluster := &v1beta1.Cluster{
					ObjectMeta: metav1.ObjectMeta{
						GenerateName: "cluster-",
						Namespace:    namespace,
					},
				}

				err := k8sClient.Create(ctx, cluster)
				Expect(err).To(Not(HaveOccurred()))

				Expect(cluster.Spec.Mode).To(Equal(v1beta1.SharedClusterMode))
				Expect(cluster.Spec.Agents).To(Equal(new(int32(0))))
				Expect(cluster.Spec.Servers).To(Equal(new(int32(1))))
				Expect(cluster.Spec.Version).To(BeEmpty())

				Expect(cluster.Spec.CustomCAs).To(BeNil())

				// sync
				// enabled by default
				Expect(cluster.Spec.Sync).To(Not(BeNil()))
				Expect(cluster.Spec.Sync.ConfigMaps.Enabled).To(BeTrue())
				Expect(cluster.Spec.Sync.PersistentVolumeClaims.Enabled).To(BeTrue())
				Expect(cluster.Spec.Sync.Secrets.Enabled).To(BeTrue())
				Expect(cluster.Spec.Sync.Services.Enabled).To(BeTrue())
				// disabled by default
				Expect(cluster.Spec.Sync.Ingresses.Enabled).To(BeFalse())
				Expect(cluster.Spec.Sync.PriorityClasses.Enabled).To(BeFalse())

				Expect(cluster.Spec.Persistence.Type).To(Equal(v1beta1.DynamicPersistenceMode))
				Expect(cluster.Spec.Persistence.StorageRequestSize.Equal(resource.MustParse("2G"))).To(BeTrue())

				Expect(cluster.Status.Phase).To(Equal(v1beta1.ClusterUnknown))

				serverVersion, err := k8s.ServerVersion()
				Expect(err).To(Not(HaveOccurred()))

				Eventually(func() string {
					err := k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)
					Expect(err).To(Not(HaveOccurred()))

					return cluster.Status.HostVersion
				}).
					WithTimeout(time.Second * 30).
					WithPolling(time.Second).
					Should(Equal(serverVersion.GitVersion))

				// the shared mode Service CIDR is the one of the host
				var hostServiceCIDR networkingv1.ServiceCIDR

				Eventually(func(g Gomega) {
					g.Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "kubernetes"}, &hostServiceCIDR)).To(Succeed())
					g.Expect(hostServiceCIDR.Spec.CIDRs).NotTo(BeEmpty())

					g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)).To(Succeed())
					g.Expect(cluster.Status.ServiceCIDR).To(Equal(hostServiceCIDR.Spec.CIDRs[0]))
				}).
					WithTimeout(time.Second * 30).
					WithPolling(time.Second).
					Should(Succeed())

				// check NetworkPolicy
				expectedNetworkPolicy := &networkingv1.NetworkPolicy{
					ObjectMeta: metav1.ObjectMeta{
						Name:      k3kcontroller.SafeConcatNameWithPrefix(cluster.Name),
						Namespace: cluster.Namespace,
					},
				}

				err = k8sClient.Get(ctx, client.ObjectKeyFromObject(expectedNetworkPolicy), expectedNetworkPolicy)
				Expect(err).To(Not(HaveOccurred()))

				spec := expectedNetworkPolicy.Spec
				Expect(spec.PolicyTypes).To(HaveLen(2))
				Expect(spec.PolicyTypes).To(ContainElement(networkingv1.PolicyTypeEgress))
				Expect(spec.PolicyTypes).To(ContainElement(networkingv1.PolicyTypeIngress))

				Expect(spec.Ingress).To(Equal([]networkingv1.NetworkPolicyIngressRule{{}}))

				// the policy should only select synced workload pods, leaving the k3k infra
				// pods (kubelet, server) unrestricted so they can reach the host API server
				Expect(spec.PodSelector.MatchExpressions).To(ConsistOf(metav1.LabelSelectorRequirement{
					Key:      translate.ClusterNameLabel,
					Operator: metav1.LabelSelectorOpExists,
				}))
			})

			When("a host Node advertises a non-default PodCIDR", func() {
				It("excludes the real PodCIDR from the NetworkPolicy egress, not a hardcoded guess", func() {
					node := &corev1.Node{
						ObjectMeta: metav1.ObjectMeta{GenerateName: "node-"},
						Spec:       corev1.NodeSpec{PodCIDR: "192.168.77.0/24"},
					}

					Expect(k8sClient.Create(ctx, node)).To(Succeed())
					DeferCleanup(func() {
						Expect(k8sClient.Delete(context.Background(), node)).To(Succeed())
					})

					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					expectedNetworkPolicy := &networkingv1.NetworkPolicy{
						ObjectMeta: metav1.ObjectMeta{
							Name:      k3kcontroller.SafeConcatNameWithPrefix(cluster.Name),
							Namespace: cluster.Namespace,
						},
					}

					Eventually(func(g Gomega) {
						err := k8sClient.Get(ctx, client.ObjectKeyFromObject(expectedNetworkPolicy), expectedNetworkPolicy)
						g.Expect(err).To(Not(HaveOccurred()))

						egressPeers := expectedNetworkPolicy.Spec.Egress[0].To
						g.Expect(egressPeers).To(ContainElement(networkingv1.NetworkPolicyPeer{
							IPBlock: &networkingv1.IPBlock{
								CIDR:   "0.0.0.0/0",
								Except: []string{"192.168.77.0/24"},
							},
						}))
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())
				})
			})

			When("exposing the cluster with nodePort", func() {
				It("will have a NodePort service", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								NodePort: &v1beta1.NodePortConfig{},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					var service corev1.Service

					Eventually(func() corev1.ServiceType {
						serviceKey := client.ObjectKey{
							Name:      server.ServiceName(cluster.Name),
							Namespace: cluster.Namespace,
						}

						err := k8sClient.Get(ctx, serviceKey, &service)
						Expect(client.IgnoreNotFound(err)).To(Not(HaveOccurred()))

						return service.Spec.Type
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Equal(corev1.ServiceTypeNodePort))
				})

				It("will have the specified ports exposed when specified", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								NodePort: &v1beta1.NodePortConfig{
									ServerPort: new(int32(30010)),
									EtcdPort:   new(int32(30011)),
								},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					var service corev1.Service

					Eventually(func() corev1.ServiceType {
						serviceKey := client.ObjectKey{
							Name:      server.ServiceName(cluster.Name),
							Namespace: cluster.Namespace,
						}

						err := k8sClient.Get(ctx, serviceKey, &service)
						Expect(client.IgnoreNotFound(err)).To(Not(HaveOccurred()))

						return service.Spec.Type
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Equal(corev1.ServiceTypeNodePort))

					servicePorts := service.Spec.Ports
					Expect(servicePorts).NotTo(BeEmpty())
					Expect(servicePorts).To(HaveLen(2))

					serverPort := servicePorts[0]
					Expect(serverPort.Name).To(Equal("k3s-server-port"))
					Expect(serverPort.Port).To(BeEquivalentTo(443))
					Expect(serverPort.NodePort).To(BeEquivalentTo(30010))

					etcdPort := servicePorts[1]
					Expect(etcdPort.Name).To(Equal("k3s-etcd-port"))
					Expect(etcdPort.Port).To(BeEquivalentTo(2379))
					Expect(etcdPort.NodePort).To(BeEquivalentTo(30011))
				})

				It("will not expose the port when out of range", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								NodePort: &v1beta1.NodePortConfig{
									EtcdPort: new(int32(2222)),
								},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					var service corev1.Service

					Eventually(func() corev1.ServiceType {
						serviceKey := client.ObjectKey{
							Name:      server.ServiceName(cluster.Name),
							Namespace: cluster.Namespace,
						}

						err := k8sClient.Get(ctx, serviceKey, &service)
						Expect(client.IgnoreNotFound(err)).To(Not(HaveOccurred()))

						return service.Spec.Type
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Equal(corev1.ServiceTypeNodePort))

					servicePorts := service.Spec.Ports
					Expect(servicePorts).NotTo(BeEmpty())
					Expect(servicePorts).To(HaveLen(1))

					serverPort := servicePorts[0]
					Expect(serverPort.Name).To(Equal("k3s-server-port"))
					Expect(serverPort.Port).To(BeEquivalentTo(443))
					Expect(serverPort.TargetPort.IntValue()).To(BeEquivalentTo(6443))
				})
			})

			When("exposing the cluster with loadbalancer", func() {
				It("will have a LoadBalancer service with the default ports exposed", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								LoadBalancer: &v1beta1.LoadBalancerConfig{},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					var service corev1.Service

					Eventually(func() error {
						serviceKey := client.ObjectKey{
							Name:      server.ServiceName(cluster.Name),
							Namespace: cluster.Namespace,
						}

						return k8sClient.Get(ctx, serviceKey, &service)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					Expect(service.Spec.Type).To(Equal(corev1.ServiceTypeLoadBalancer))

					loadBalancerClass := service.Spec.LoadBalancerClass
					Expect(loadBalancerClass).To(BeNil())

					servicePorts := service.Spec.Ports
					Expect(servicePorts).NotTo(BeEmpty())
					Expect(servicePorts).To(HaveLen(2))

					serverPort := servicePorts[0]
					Expect(serverPort.Name).To(Equal("k3s-server-port"))
					Expect(serverPort.Port).To(BeEquivalentTo(443))
					Expect(serverPort.TargetPort.IntValue()).To(BeEquivalentTo(6443))

					etcdPort := servicePorts[1]
					Expect(etcdPort.Name).To(Equal("k3s-etcd-port"))
					Expect(etcdPort.Port).To(BeEquivalentTo(2379))
					Expect(etcdPort.TargetPort.IntValue()).To(BeEquivalentTo(2379))
				})

				It("will have a LoadBalancer service with the specified class", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								LoadBalancer: &v1beta1.LoadBalancerConfig{
									LoadBalancerClass: new(string("example.com/public-vip")),
								},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					var service corev1.Service

					Eventually(func() error {
						serviceKey := client.ObjectKey{
							Name:      server.ServiceName(cluster.Name),
							Namespace: cluster.Namespace,
						}

						return k8sClient.Get(ctx, serviceKey, &service)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					Expect(service.Spec.Type).To(Equal(corev1.ServiceTypeLoadBalancer))

					loadBalancerClass := service.Spec.LoadBalancerClass
					Expect(loadBalancerClass).To(Equal(new("example.com/public-vip")))
				})

				// Kubernetes does not allow the loadBalancerClass of a LoadBalancer Service to be
				// added, changed or removed, so the Cluster must reject the same updates instead of
				// accepting them and failing to reconcile the Service.
				DescribeTable("updating the loadBalancerClass",
					func(from, to *v1beta1.ExposeConfig, allowed bool) {
						cluster := &v1beta1.Cluster{
							ObjectMeta: metav1.ObjectMeta{
								GenerateName: "cluster-",
								Namespace:    namespace,
							},
							Spec: v1beta1.ClusterSpec{
								Expose: from,
							},
						}

						Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

						patch := client.MergeFrom(cluster.DeepCopy())
						cluster.Spec.Expose = to

						err := k8sClient.Patch(ctx, cluster, patch)
						if allowed {
							Expect(err).To(Not(HaveOccurred()))
						} else {
							Expect(err).To(HaveOccurred())
							Expect(apierrors.IsInvalid(err)).To(BeTrue())
							Expect(err.Error()).To(ContainSubstring("loadBalancerClass cannot be added, changed or removed"))
						}
					},
					Entry("rejects adding a class",
						lbExpose(nil), lbExpose(new("example.com/a")), false),
					Entry("rejects changing the class",
						lbExpose(new("example.com/a")), lbExpose(new("example.com/b")), false),
					Entry("rejects removing the class",
						lbExpose(new("example.com/a")), lbExpose(nil), false),
					Entry("allows keeping the class while changing the ports",
						lbExpose(new("example.com/a")),
						&v1beta1.ExposeConfig{LoadBalancer: &v1beta1.LoadBalancerConfig{
							LoadBalancerClass: new("example.com/a"),
							ServerPort:        new(int32(6443)),
						}},
						true),
					Entry("allows setting a class when switching from nodePort",
						&v1beta1.ExposeConfig{NodePort: &v1beta1.NodePortConfig{}}, lbExpose(new("example.com/a")), true),
					Entry("allows switching from a class to nodePort",
						lbExpose(new("example.com/a")), &v1beta1.ExposeConfig{NodePort: &v1beta1.NodePortConfig{}}, true),
				)

				It("will set the class on the Service when switching from nodePort", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{NodePort: &v1beta1.NodePortConfig{}},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					serviceKey := client.ObjectKey{
						Name:      server.ServiceName(cluster.Name),
						Namespace: cluster.Namespace,
					}

					var service corev1.Service

					Eventually(func(g Gomega) {
						g.Expect(k8sClient.Get(ctx, serviceKey, &service)).To(Succeed())
						g.Expect(service.Spec.Type).To(Equal(corev1.ServiceTypeNodePort))
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					patch := client.MergeFrom(cluster.DeepCopy())
					cluster.Spec.Expose = lbExpose(new("example.com/a"))
					Expect(k8sClient.Patch(ctx, cluster, patch)).To(Succeed())

					Eventually(func(g Gomega) {
						g.Expect(k8sClient.Get(ctx, serviceKey, &service)).To(Succeed())
						g.Expect(service.Spec.Type).To(Equal(corev1.ServiceTypeLoadBalancer))
						g.Expect(service.Spec.LoadBalancerClass).To(Equal(new("example.com/a")))
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())
				})
			})

			When("exposing the cluster with ingress", func() {
				It("will not be provisioned without a DNS name in the tlsSANs", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								Ingress: &v1beta1.IngressConfig{},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					// the Ingress hosts come from the tlsSANs: without one the generated
					// Ingress would have no rules and be rejected by the API server, so
					// the cluster should stay Pending with a validation error instead.
					Eventually(func(g Gomega) {
						err := k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)
						g.Expect(err).To(Not(HaveOccurred()))

						g.Expect(cluster.Status.Phase).To(Equal(v1beta1.ClusterPending))

						readyCondition := meta.FindStatusCondition(cluster.Status.Conditions, "Ready")
						g.Expect(readyCondition).To(Not(BeNil()))
						g.Expect(readyCondition.Status).To(Equal(metav1.ConditionFalse))
						g.Expect(readyCondition.Reason).To(Equal("ValidationFailed"))
						g.Expect(readyCondition.Message).To(ContainSubstring("spec.tlsSANs"))
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					// no invalid Ingress should have been submitted
					ingressKey := client.ObjectKey{
						Name:      server.IngressName(cluster.Name),
						Namespace: cluster.Namespace,
					}

					var ingress networkingv1.Ingress
					Expect(apierrors.IsNotFound(k8sClient.Get(ctx, ingressKey, &ingress))).To(BeTrue())
				})

				It("will create an Ingress with only the DNS names from the tlsSANs", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							// the IP is not a valid Ingress host and must be skipped
							TLSSANs: []string{"10.0.0.5", "my-cluster.example.com"},
							Expose: &v1beta1.ExposeConfig{
								Ingress: &v1beta1.IngressConfig{
									IngressClassName: "nginx",
									Annotations: map[string]string{
										"nginx.ingress.kubernetes.io/ssl-passthrough": "true",
									},
								},
							},
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					ingressKey := client.ObjectKey{
						Name:      server.IngressName(cluster.Name),
						Namespace: cluster.Namespace,
					}

					var ingress networkingv1.Ingress

					Eventually(func() error {
						return k8sClient.Get(ctx, ingressKey, &ingress)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					Expect(ingress.Spec.IngressClassName).To(Equal(new("nginx")))
					Expect(ingress.Annotations).To(HaveKeyWithValue("nginx.ingress.kubernetes.io/ssl-passthrough", "true"))

					Expect(ingress.Spec.Rules).To(HaveLen(1))
					Expect(ingress.Spec.Rules[0].Host).To(Equal("my-cluster.example.com"))

					backend := ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service
					Expect(backend.Name).To(Equal(server.ServiceName(cluster.Name)))
					Expect(backend.Port.Number).To(BeEquivalentTo(443))
				})
			})

			When("exposing the cluster with nodePort and loadbalancer", func() {
				It("will fail", func() {
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Expose: &v1beta1.ExposeConfig{
								LoadBalancer: &v1beta1.LoadBalancerConfig{},
								NodePort:     &v1beta1.NodePortConfig{},
							},
						},
					}

					err := k8sClient.Create(ctx, cluster)
					Expect(err).To(HaveOccurred())
				})
			})

			When("using a PriorityClass that doesn't exist", func() {
				It("will not be provisioned until the PriorityClass is created", func() {
					priorityClassName := namespace + "-pc"

					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							PriorityClass: priorityClassName,
						},
					}

					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					Eventually(func(g Gomega) {
						err := k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)
						g.Expect(err).To(Not(HaveOccurred()))

						g.Expect(cluster.Status.Phase).To(Equal(v1beta1.ClusterPending))

						readyCondition := meta.FindStatusCondition(cluster.Status.Conditions, "Ready")
						g.Expect(readyCondition).To(Not(BeNil()))
						g.Expect(readyCondition.Status).To(Equal(metav1.ConditionFalse))
						g.Expect(readyCondition.Reason).To(Equal("ValidationFailed"))
						g.Expect(readyCondition.Message).To(ContainSubstring(priorityClassName))
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					statefulSetKey := client.ObjectKey{
						Name:      k3kcontroller.SafeConcatNameWithPrefix(cluster.Name, "server"),
						Namespace: cluster.Namespace,
					}

					// no server StatefulSet should have been created
					var statefulSet appsv1.StatefulSet
					Expect(apierrors.IsNotFound(k8sClient.Get(ctx, statefulSetKey, &statefulSet))).To(BeTrue())

					priorityClass := &schedulingv1.PriorityClass{
						ObjectMeta: metav1.ObjectMeta{Name: priorityClassName},
						Value:      100,
					}
					Expect(k8sClient.Create(ctx, priorityClass)).To(Succeed())

					DeferCleanup(func() {
						Expect(k8sClient.Delete(ctx, priorityClass)).To(Succeed())
					})

					Eventually(func() error {
						return k8sClient.Get(ctx, statefulSetKey, &statefulSet)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					Expect(statefulSet.Spec.Template.Spec.PriorityClassName).To(Equal(priorityClassName))
				})
			})

			When("setting the persistence storageRequestSize", func() {
				DescribeTable("validates the size is greater than zero",
					func(size string, wantErr bool) {
						storageRequestSize := resource.MustParse(size)

						cluster := &v1beta1.Cluster{
							ObjectMeta: metav1.ObjectMeta{
								GenerateName: "cluster-",
								Namespace:    namespace,
							},
							Spec: v1beta1.ClusterSpec{
								Persistence: v1beta1.PersistenceConfig{
									Type:               v1beta1.DynamicPersistenceMode,
									StorageRequestSize: &storageRequestSize,
								},
							},
						}

						err := k8sClient.Create(ctx, cluster)
						if !wantErr {
							Expect(err).To(Not(HaveOccurred()))
							return
						}

						Expect(apierrors.IsInvalid(err)).To(BeTrue())
						Expect(err.Error()).To(ContainSubstring("storageRequestSize must be greater than zero"))
					},
					Entry("a positive size is accepted", "2G", false),
					Entry("a fractional size is accepted", "0.5Gi", false),
					Entry("a negative size is rejected", "-1G", true),
					Entry("a zero size is rejected", "0", true),
				)

				// storageRequestSize is an int-or-string field, so the rule must also handle integer values.
				DescribeTable("validates integer sizes",
					func(size int64, wantErr bool) {
						cluster := &unstructured.Unstructured{}
						cluster.SetGroupVersionKind(v1beta1.SchemeGroupVersion.WithKind("Cluster"))
						cluster.SetGenerateName("cluster-")
						cluster.SetNamespace(namespace)

						err := unstructured.SetNestedField(cluster.Object, size, "spec", "persistence", "storageRequestSize")
						Expect(err).To(Not(HaveOccurred()))

						err = k8sClient.Create(ctx, cluster)
						if !wantErr {
							Expect(err).To(Not(HaveOccurred()))
							return
						}

						Expect(apierrors.IsInvalid(err)).To(BeTrue())
						Expect(err.Error()).To(ContainSubstring("storageRequestSize must be greater than zero"))
					},
					Entry("a positive integer is accepted", int64(2000000000), false),
					Entry("a negative integer is rejected", int64(-1), true),
					Entry("a zero integer is rejected", int64(0), true),
				)
			})

			When("referencing a Secret in another namespace", func() {
				DescribeTable("will not be provisioned and will not read the Secret",
					func(setRef func(spec *v1beta1.ClusterSpec, secretNamespace string), wantMessage string) {
						otherNamespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "ns-"}}
						Expect(k8sClient.Create(ctx, otherNamespace)).To(Succeed())

						otherSecret := &corev1.Secret{
							ObjectMeta: metav1.ObjectMeta{Name: "other-secret", Namespace: otherNamespace.Name},
							Data:       map[string][]byte{"token": []byte("other-namespace-value")},
						}
						Expect(k8sClient.Create(ctx, otherSecret)).To(Succeed())

						cluster := &v1beta1.Cluster{
							ObjectMeta: metav1.ObjectMeta{
								GenerateName: "cluster-",
								Namespace:    namespace,
							},
						}
						setRef(&cluster.Spec, otherNamespace.Name)

						Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

						Eventually(func(g Gomega) {
							err := k8sClient.Get(ctx, client.ObjectKeyFromObject(cluster), cluster)
							g.Expect(err).To(Not(HaveOccurred()))

							g.Expect(cluster.Status.Phase).To(Equal(v1beta1.ClusterPending))

							readyCondition := meta.FindStatusCondition(cluster.Status.Conditions, "Ready")
							g.Expect(readyCondition).To(Not(BeNil()))
							g.Expect(readyCondition.Status).To(Equal(metav1.ConditionFalse))
							g.Expect(readyCondition.Reason).To(Equal("ValidationFailed"))
							g.Expect(readyCondition.Message).To(ContainSubstring(wantMessage))
						}).
							WithTimeout(time.Second * 30).
							WithPolling(time.Second).
							Should(Succeed())

						// the Secret value must not be copied into the Cluster namespace
						var secrets corev1.SecretList
						Expect(k8sClient.List(ctx, &secrets, client.InNamespace(namespace))).To(Succeed())

						for _, secret := range secrets.Items {
							for _, value := range secret.Data {
								Expect(string(value)).To(Not(ContainSubstring("other-namespace-value")))
							}
						}
					},
					Entry("tokenSecretRef", func(spec *v1beta1.ClusterSpec, secretNamespace string) {
						spec.TokenSecretRef = &corev1.SecretReference{Name: "other-secret", Namespace: secretNamespace}
					}, "spec.tokenSecretRef.namespace"),
					Entry("addons", func(spec *v1beta1.ClusterSpec, secretNamespace string) {
						spec.Addons = []v1beta1.Addon{{SecretRef: "other-secret", SecretNamespace: secretNamespace}}
					}, "spec.addons"),
				)
			})

			When("adding addons to the cluster", func() {
				It("will create a statefulset with the correct addon volumes and volume mounts", func() {
					// Create the addon secret first
					addonSecret := &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "test-addon",
							Namespace: namespace,
						},
						Data: map[string][]byte{
							"manifest.yaml": []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test-cm\n"),
						},
					}
					Expect(k8sClient.Create(ctx, addonSecret)).To(Succeed())

					// Create the cluster with an addon referencing the secret
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Addons: []v1beta1.Addon{
								{
									SecretRef: "test-addon",
								},
							},
						},
					}
					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					// Wait for the statefulset to be created and verify volumes/mounts
					var statefulSet appsv1.StatefulSet

					statefulSetName := k3kcontroller.SafeConcatNameWithPrefix(cluster.Name, "server")

					Eventually(func() error {
						return k8sClient.Get(ctx, client.ObjectKey{
							Name:      statefulSetName,
							Namespace: cluster.Namespace,
						}, &statefulSet)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					// Verify the addon volume exists
					var addonVolume *corev1.Volume

					for i := range statefulSet.Spec.Template.Spec.Volumes {
						v := &statefulSet.Spec.Template.Spec.Volumes[i]
						if v.Name == "addon-test-addon" {
							addonVolume = v
							break
						}
					}

					Expect(addonVolume).NotTo(BeNil(), "addon volume should exist")
					Expect(addonVolume.VolumeSource.Secret).NotTo(BeNil())
					Expect(addonVolume.VolumeSource.Secret.SecretName).To(Equal("test-addon"))

					// Verify the addon volume mount exists in the first container
					containers := statefulSet.Spec.Template.Spec.Containers
					Expect(containers).NotTo(BeEmpty())

					var addonMount *corev1.VolumeMount

					for i := range containers[0].VolumeMounts {
						m := &containers[0].VolumeMounts[i]
						if m.Name == "addon-test-addon" {
							addonMount = m
							break
						}
					}

					Expect(addonMount).NotTo(BeNil(), "addon volume mount should exist")
					Expect(addonMount.MountPath).To(Equal("/var/lib/rancher/k3s/server/manifests/test-addon"))
					Expect(addonMount.ReadOnly).To(BeTrue())
				})

				It("will create volumes for multiple addons in the correct order", func() {
					// Create multiple addon secrets
					addonSecret1 := &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "addon-one",
							Namespace: namespace,
						},
						Data: map[string][]byte{
							"manifest.yaml": []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-one\n"),
						},
					}
					addonSecret2 := &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "addon-two",
							Namespace: namespace,
						},
						Data: map[string][]byte{
							"manifest.yaml": []byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm-two\n"),
						},
					}

					Expect(k8sClient.Create(ctx, addonSecret1)).To(Succeed())
					Expect(k8sClient.Create(ctx, addonSecret2)).To(Succeed())

					// Create the cluster with multiple addons in specific order
					cluster := &v1beta1.Cluster{
						ObjectMeta: metav1.ObjectMeta{
							GenerateName: "cluster-",
							Namespace:    namespace,
						},
						Spec: v1beta1.ClusterSpec{
							Addons: []v1beta1.Addon{
								{SecretRef: "addon-one"},
								{SecretRef: "addon-two"},
							},
						},
					}
					Expect(k8sClient.Create(ctx, cluster)).To(Succeed())

					// Wait for the statefulset to be created
					var statefulSet appsv1.StatefulSet

					statefulSetName := k3kcontroller.SafeConcatNameWithPrefix(cluster.Name, "server")

					Eventually(func() error {
						return k8sClient.Get(ctx, client.ObjectKey{
							Name:      statefulSetName,
							Namespace: cluster.Namespace,
						}, &statefulSet)
					}).
						WithTimeout(time.Second * 30).
						WithPolling(time.Second).
						Should(Succeed())

					// Verify both addon volumes exist and are in the correct order
					volumes := statefulSet.Spec.Template.Spec.Volumes

					// Extract only addon volumes (those starting with "addon-")
					var addonVolumes []corev1.Volume

					for _, v := range volumes {
						if strings.HasPrefix(v.Name, "addon-") {
							addonVolumes = append(addonVolumes, v)
						}
					}

					Expect(addonVolumes).To(HaveLen(2))
					Expect(addonVolumes[0].Name).To(Equal("addon-addon-one"))
					Expect(addonVolumes[1].Name).To(Equal("addon-addon-two"))

					// Verify both addon volume mounts exist and are in the correct order
					containers := statefulSet.Spec.Template.Spec.Containers
					Expect(containers).NotTo(BeEmpty())

					// Extract only addon mounts (those starting with "addon-")
					var addonMounts []corev1.VolumeMount

					for _, m := range containers[0].VolumeMounts {
						if strings.HasPrefix(m.Name, "addon-") {
							addonMounts = append(addonMounts, m)
						}
					}

					Expect(addonMounts).To(HaveLen(2))
					Expect(addonMounts[0].Name).To(Equal("addon-addon-one"))
					Expect(addonMounts[0].MountPath).To(Equal("/var/lib/rancher/k3s/server/manifests/addon-one"))
					Expect(addonMounts[1].Name).To(Equal("addon-addon-two"))
					Expect(addonMounts[1].MountPath).To(Equal("/var/lib/rancher/k3s/server/manifests/addon-two"))
				})
			})
		})
	})
})

// lbExpose returns an expose config for a LoadBalancer with the given class.
func lbExpose(loadBalancerClass *string) *v1beta1.ExposeConfig {
	return &v1beta1.ExposeConfig{
		LoadBalancer: &v1beta1.LoadBalancerConfig{
			LoadBalancerClass: loadBalancerClass,
		},
	}
}
