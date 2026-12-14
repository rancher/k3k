package e2e_test

import (
	"context"
	"fmt"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	fwk3k "github.com/rancher/k3k/tests/framework/k3k"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = When("a shared mode cluster is created", Ordered, Label(syncTestsLabel), func() {
	var (
		virtualCluster   *VirtualCluster
		virtualConfigMap *corev1.ConfigMap
		virtualService   *corev1.Service
	)

	BeforeAll(func() {
		virtualCluster = NewVirtualCluster()

		DeferCleanup(func() {
			fwk3k.DeleteNamespaces(k8s, virtualCluster.Cluster.Namespace)
		})
	})

	When("a ConfigMap is created in the virtual cluster", func() {
		BeforeAll(func() {
			ctx := GinkgoT().Context()

			virtualConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-cm",
					Namespace: "default",
				},
			}

			var err error

			virtualConfigMap, err = virtualCluster.Client.CoreV1().ConfigMaps("default").Create(ctx, virtualConfigMap, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))
		})

		It("is replicated in the host cluster", func() {
			ctx := GinkgoT().Context()

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualConfigMap)

			// check that the ConfigMap is synced in the host cluster
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().ConfigMaps(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})
	})

	When("a Service is created in the virtual cluster", func() {
		BeforeAll(func() {
			ctx := GinkgoT().Context()

			virtualService = &corev1.Service{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-svc",
					Namespace: "default",
				},
				Spec: corev1.ServiceSpec{
					Type:  corev1.ServiceTypeClusterIP,
					Ports: []corev1.ServicePort{{Port: 8888}},
				},
			}

			var err error

			virtualService, err = virtualCluster.Client.CoreV1().Services("default").Create(ctx, virtualService, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))
		})

		It("is replicated in the host cluster", func() {
			ctx := GinkgoT().Context()

			// the synced Service keeps its virtual ClusterIP, so it must be in the host Service CIDR
			var hostServiceCIDR networkingv1.ServiceCIDR
			Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "kubernetes"}, &hostServiceCIDR)).To(Succeed())
			Expect(hostServiceCIDR.Spec.CIDRs).NotTo(BeEmpty())

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(virtualCluster.Cluster), virtualCluster.Cluster)).To(Succeed())
			Expect(virtualCluster.Cluster.Status.ServiceCIDR).To(Equal(hostServiceCIDR.Spec.CIDRs[0]))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualService)

			// check that the Service is synced in the host cluster
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Services(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})
	})
	When("the secrets sync is updated with a set based label selector", func() {
		BeforeAll(func() {
			ctx := GinkgoT().Context()

			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(virtualCluster.Cluster), virtualCluster.Cluster)
			Expect(err).To(Not(HaveOccurred()))

			virtualCluster.Cluster.Spec.Sync.Secrets = v1beta1.SecretSyncConfig{
				Enabled: true,
				LabelSelector: &metav1.LabelSelector{
					MatchExpressions: []metav1.LabelSelectorRequirement{
						{
							Key:      "tier",
							Operator: metav1.LabelSelectorOpIn,
							Values:   []string{"frontend", "backend"},
						},
					},
				},
			}
			err = k8sClient.Update(ctx, virtualCluster.Cluster)
			Expect(err).To(Not(HaveOccurred()))
		})
		It("sync secrets with labels in set", func() {
			ctx := GinkgoT().Context()
			virtualSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret-in-set",
					Namespace: "default",
					Labels: map[string]string{
						"tier": "frontend",
					},
				},
			}

			virtualSecret, err := virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualSecret)

			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})

		It("will not sync secrets with labels not in set", func() {
			ctx := GinkgoT().Context()
			virtualSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret-not-in-set",
					Namespace: "default",
					Labels: map[string]string{
						"tier": "cache",
					},
				},
			}

			virtualSecret, err := virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualSecret)

			Consistently(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Second * 15).
				WithPolling(time.Second).
				Should(Succeed())
		})

		It("deletes a synced secret that no longer matches the selector", func() {
			ctx := GinkgoT().Context()
			virtualSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret-relabeled",
					Namespace: "default",
					Labels:    map[string]string{"tier": "frontend"},
				},
			}

			virtualSecret, err := virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualSecret)

			By("waiting for the secret to be synced to the host")
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			By("relabeling the secret so it no longer matches the selector")

			patch := []byte(`{"metadata":{"labels":{"tier":"cache"}}}`)
			_, err = virtualCluster.Client.CoreV1().Secrets("default").Patch(ctx, virtualSecret.Name, types.MergePatchType, patch, metav1.PatchOptions{})
			Expect(err).To(Not(HaveOccurred()))

			By("deleting the secret in the virtual cluster")

			err = virtualCluster.Client.CoreV1().Secrets("default").Delete(ctx, virtualSecret.Name, metav1.DeleteOptions{})
			Expect(err).To(Not(HaveOccurred()))

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.CoreV1().Secrets("default").Get(ctx, virtualSecret.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})
	})

	When("the sync configuration changes after resources were synced", func() {
		// updateSync applies fn to the sync configuration of the virtual cluster, retrying on conflicts
		updateSync := func(fn func(sync *v1beta1.SyncConfig)) {
			GinkgoHelper()

			Eventually(func(g Gomega) {
				ctx := GinkgoT().Context()

				g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(virtualCluster.Cluster), virtualCluster.Cluster)).To(Succeed())
				fn(virtualCluster.Cluster.Spec.Sync)
				g.Expect(k8sClient.Update(ctx, virtualCluster.Cluster)).To(Succeed())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		}

		newIngress := func(name string) *networkingv1.Ingress {
			pathType := networkingv1.PathTypePrefix

			return &networkingv1.Ingress{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
				Spec: networkingv1.IngressSpec{
					Rules: []networkingv1.IngressRule{{
						Host: name + ".example.com",
						IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{{
								Path:     "/",
								PathType: &pathType,
								Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
									Name: "test-svc",
									Port: networkingv1.ServiceBackendPort{Number: 8888},
								}},
							}},
						}},
					}},
				},
			}
		}

		// waitForIngressSelector waits for the syncer to observe a selector added to the Ingresses sync config.
		// The syncer reads the Cluster from an informer cache, so it can lag behind the update, and an Ingress
		// deleted in the meantime would be handled with the old config. An Ingress that doesn't match the selector
		// is synced to the host if the syncer still has the old config, so create them until one is left alone.
		waitForIngressSelector := func() {
			GinkgoHelper()

			ctx := GinkgoT().Context()
			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			attempt := 0

			Eventually(func(g Gomega) {
				attempt++

				probe, err := virtualCluster.Client.NetworkingV1().Ingresses("default").Create(ctx, newIngress(fmt.Sprintf("test-ingress-probe-%d", attempt)), metav1.CreateOptions{})
				g.Expect(err).To(Not(HaveOccurred()))

				defer func() {
					_ = virtualCluster.Client.NetworkingV1().Ingresses("default").Delete(ctx, probe.Name, metav1.DeleteOptions{})
				}()

				// give the syncer time to sync the probe if it still has the old config
				time.Sleep(time.Second * 5)

				namespacedName := hostTranslator.NamespacedName(probe)
				_, err = k8s.NetworkingV1().Ingresses(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "the syncer didn't observe the selector yet")
			}).
				WithTimeout(time.Minute * 2).
				WithPolling(time.Second).
				Should(Succeed())
		}

		It("deletes a synced ingress when a selector that doesn't match it is added", func() {
			ctx := GinkgoT().Context()

			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.Ingresses = v1beta1.IngressSyncConfig{Enabled: true}
			})

			virtualIngress := newIngress("test-ingress-selector-added")

			virtualIngress, err := virtualCluster.Client.NetworkingV1().Ingresses("default").Create(ctx, virtualIngress, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualIngress)

			By("waiting for the ingress to be synced to the host")
			Eventually(func(g Gomega) {
				_, err := k8s.NetworkingV1().Ingresses(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			By("adding a selector the ingress doesn't match")
			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.Ingresses.LabelSelector = &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}}
			})

			By("waiting for the syncer to observe the selector")
			waitForIngressSelector()

			By("deleting the ingress in the virtual cluster")

			err = virtualCluster.Client.NetworkingV1().Ingresses("default").Delete(ctx, virtualIngress.Name, metav1.DeleteOptions{})
			Expect(err).To(Not(HaveOccurred()))

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.NetworkingV1().Ingresses("default").Get(ctx, virtualIngress.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			Eventually(func(g Gomega) {
				_, err := k8s.NetworkingV1().Ingresses(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})

		It("deletes a synced secret when the secrets sync is disabled", func() {
			ctx := GinkgoT().Context()

			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.Secrets = v1beta1.SecretSyncConfig{Enabled: true}
			})

			virtualSecret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "test-secret-sync-disabled", Namespace: "default"}}

			virtualSecret, err := virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualSecret)

			By("waiting for the secret to be synced to the host")
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			By("disabling the secrets sync")
			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.Secrets.Enabled = false
			})

			By("deleting the secret in the virtual cluster")

			err = virtualCluster.Client.CoreV1().Secrets("default").Delete(ctx, virtualSecret.Name, metav1.DeleteOptions{})
			Expect(err).To(Not(HaveOccurred()))

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.CoreV1().Secrets("default").Get(ctx, virtualSecret.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})

		for _, tc := range []struct {
			name       string
			pvName     string
			pvLabels   map[string]string
			finalizers []string
		}{
			{name: "never synced", pvName: "test-user-pv", finalizers: []string{"e2e.k3k.io/hold"}},
			// the finalizers are writable by the users of the virtual cluster, so having ours doesn't prove the PVC was synced
			{name: "never synced but has the k3k finalizer", pvName: "test-user-pv-finalizer", finalizers: []string{"e2e.k3k.io/hold", "pvc.k3k.io/finalizer"}},
			// the label of the PVs created by the syncer is writable too, the host PVC is what proves that the PVC was synced
			{
				name:       "never synced but has the k3k finalizer, and the PV has the label of the PVs of the syncer",
				pvName:     "test-user-pv-label",
				pvLabels:   map[string]string{"pod.k3k.io/pseudoPV": "true"},
				finalizers: []string{"e2e.k3k.io/hold", "pvc.k3k.io/finalizer"},
			},
		} {
			It(fmt.Sprintf("keeps a user-created PersistentVolume when deleting a PVC that was %s", tc.name), func() {
				ctx := GinkgoT().Context()

				updateSync(func(sync *v1beta1.SyncConfig) {
					sync.PersistentVolumeClaims = v1beta1.PersistentVolumeClaimSyncConfig{
						Enabled:       true,
						LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}},
					}
				})

				// the PVC syncer deletes the PV with the same name as the PVC when handling a deletion,
				// which must not happen for a PVC it never synced
				virtualPV := &corev1.PersistentVolume{
					ObjectMeta: metav1.ObjectMeta{Name: tc.pvName, Labels: tc.pvLabels},
					Spec: corev1.PersistentVolumeSpec{
						Capacity:         corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
						AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
						StorageClassName: "",
						PersistentVolumeSource: corev1.PersistentVolumeSource{
							HostPath: &corev1.HostPathVolumeSource{Path: "/tmp/" + tc.pvName},
						},
					},
				}

				_, err := virtualCluster.Client.CoreV1().PersistentVolumes().Create(ctx, virtualPV, metav1.CreateOptions{})
				Expect(err).To(Not(HaveOccurred()))

				// a finalizer keeps the PVC terminating, otherwise it is removed before the syncer can see it
				storageClassName := ""
				virtualPVC := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:       virtualPV.Name,
						Namespace:  "default",
						Labels:     map[string]string{"sync": "no"},
						Finalizers: tc.finalizers,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
						StorageClassName: &storageClassName,
						VolumeName:       virtualPV.Name,
						Resources: corev1.VolumeResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
						},
					},
				}

				_, err = virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Create(ctx, virtualPVC, metav1.CreateOptions{})
				Expect(err).To(Not(HaveOccurred()))

				DeferCleanup(func() {
					// release the PVC, in case the spec failed before doing it
					patch := []byte(`{"metadata":{"finalizers":null}}`)
					_, _ = virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Patch(context.Background(), virtualPVC.Name, types.MergePatchType, patch, metav1.PatchOptions{})
				})

				By("deleting the PVC, which stays terminating because of the finalizer")

				err = virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Delete(ctx, virtualPVC.Name, metav1.DeleteOptions{})
				Expect(err).To(Not(HaveOccurred()))

				Eventually(func(g Gomega) {
					pvc, err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Get(ctx, virtualPVC.Name, metav1.GetOptions{})
					g.Expect(err).To(Not(HaveOccurred()))
					g.Expect(pvc.DeletionTimestamp.IsZero()).To(BeFalse())
				}).
					WithTimeout(time.Minute).
					WithPolling(time.Second).
					Should(Succeed())

				if slices.Contains(tc.finalizers, "pvc.k3k.io/finalizer") {
					// the syncer removes its finalizer when it handles the deletion, so the checks below are only
					// meaningful once it did
					By("waiting for the syncer to handle the deletion")
					Eventually(func(g Gomega) {
						pvc, err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Get(ctx, virtualPVC.Name, metav1.GetOptions{})
						g.Expect(err).To(Not(HaveOccurred()))
						g.Expect(pvc.Finalizers).To(Not(ContainElement("pvc.k3k.io/finalizer")))
					}).
						WithTimeout(time.Minute).
						WithPolling(time.Second).
						Should(Succeed())
				}

				By("checking that the PV is kept")
				Consistently(func(g Gomega) {
					pv, err := virtualCluster.Client.CoreV1().PersistentVolumes().Get(ctx, virtualPV.Name, metav1.GetOptions{})
					g.Expect(err).To(Not(HaveOccurred()))
					g.Expect(pv.DeletionTimestamp.IsZero()).To(BeTrue())
				}).
					WithTimeout(time.Second * 15).
					WithPolling(time.Second).
					Should(Succeed())
			})
		}

		// syncedPVC syncs a PVC to the host, and waits until the syncer bound it to its PV
		syncedPVC := func(name string) (*corev1.PersistentVolumeClaim, types.NamespacedName) {
			GinkgoHelper()

			ctx := GinkgoT().Context()

			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.PersistentVolumeClaims = v1beta1.PersistentVolumeClaimSyncConfig{
					Enabled:       true,
					LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}},
				}
			})

			storageClassName := ""
			virtualPVC := &corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: map[string]string{"sync": "yes"}},
				Spec: corev1.PersistentVolumeClaimSpec{
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
					StorageClassName: &storageClassName,
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
					},
				},
			}

			virtualPVC, err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Create(ctx, virtualPVC, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostName := translate.NewHostTranslator(virtualCluster.Cluster).NamespacedName(virtualPVC)

			By("waiting for the PVC to be synced to the host and bound")
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().PersistentVolumeClaims(hostName.Namespace).Get(ctx, hostName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))

				pvc, err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Get(ctx, name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
				g.Expect(pvc.Status.Phase).To(Equal(corev1.ClaimBound))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			return virtualPVC, hostName
		}

		deleteAndWaitForPVC := func(name string) {
			GinkgoHelper()

			ctx := GinkgoT().Context()

			err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Delete(ctx, name, metav1.DeleteOptions{})
			Expect(err).To(Not(HaveOccurred()))

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.CoreV1().PersistentVolumeClaims("default").Get(ctx, name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		}

		It("deletes the PV and the host copy of a synced PVC", func() {
			ctx := GinkgoT().Context()

			_, hostName := syncedPVC("test-synced-pvc")

			By("checking that the syncer created a PV for it")

			_, err := virtualCluster.Client.CoreV1().PersistentVolumes().Get(ctx, "test-synced-pvc", metav1.GetOptions{})
			Expect(err).To(Not(HaveOccurred()))

			deleteAndWaitForPVC("test-synced-pvc")

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.CoreV1().PersistentVolumes().Get(ctx, "test-synced-pvc", metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())

				_, err = k8s.CoreV1().PersistentVolumeClaims(hostName.Namespace).Get(ctx, hostName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})

		It("keeps the PV of the users that existed when its PVC was synced, even with the label of the syncer", func() {
			ctx := GinkgoT().Context()

			// the syncer uses a PV with the name of the PVC if there is one, but it didn't create it: the label is
			// writable by the users of the virtual cluster, so the syncer can't tell it apart from its own PVs
			userPV := &corev1.PersistentVolume{
				ObjectMeta: metav1.ObjectMeta{Name: "test-adopted-pv", Labels: map[string]string{"pod.k3k.io/pseudoPV": "true"}},
				Spec: corev1.PersistentVolumeSpec{
					Capacity:         corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
					StorageClassName: "",
					PersistentVolumeSource: corev1.PersistentVolumeSource{
						HostPath: &corev1.HostPathVolumeSource{Path: "/tmp/test-adopted-pv"},
					},
				},
			}

			_, err := virtualCluster.Client.CoreV1().PersistentVolumes().Create(ctx, userPV, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			syncedPVC(userPV.Name)
			deleteAndWaitForPVC(userPV.Name)

			By("checking that the PV is kept")
			Consistently(func(g Gomega) {
				pv, err := virtualCluster.Client.CoreV1().PersistentVolumes().Get(ctx, userPV.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
				g.Expect(pv.DeletionTimestamp.IsZero()).To(BeTrue())
			}).
				WithTimeout(time.Second * 15).
				WithPolling(time.Second).
				Should(Succeed())
		})

		for _, tc := range []struct {
			name       string
			secretName string
			finalizers []string
		}{
			{name: "never synced", secretName: "test-secret-never-synced", finalizers: []string{"e2e.k3k.io/hold"}},
			// the finalizers are writable by the users of the virtual cluster, so having ours doesn't prove the secret was synced
			{name: "never synced but has the k3k finalizer", secretName: "test-secret-forged-finalizer", finalizers: []string{"e2e.k3k.io/hold", "secret.k3k.io/finalizer"}},
		} {
			It(fmt.Sprintf("keeps an unrelated host secret when deleting a secret that was %s", tc.name), func() {
				ctx := GinkgoT().Context()

				updateSync(func(sync *v1beta1.SyncConfig) {
					sync.Secrets = v1beta1.SecretSyncConfig{
						Enabled:       true,
						LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}},
					}
				})

				// a finalizer keeps the secret terminating, and it doesn't match the selector so it is never synced
				virtualSecret := &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:       tc.secretName,
						Namespace:  "default",
						Labels:     map[string]string{"sync": "no"},
						Finalizers: tc.finalizers,
					},
				}

				// the syncer deletes the host object with the translated name when handling a deletion, which must
				// not happen for a secret it never synced, even if an unrelated host object has that name
				hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
				namespacedName := hostTranslator.NamespacedName(virtualSecret)

				hostSecret := &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{Name: namespacedName.Name, Namespace: namespacedName.Namespace},
					StringData: map[string]string{"key": "value"},
				}

				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Create(ctx, hostSecret, metav1.CreateOptions{})
				Expect(err).To(Not(HaveOccurred()))

				DeferCleanup(func() {
					_ = k8s.CoreV1().Secrets(namespacedName.Namespace).Delete(context.Background(), namespacedName.Name, metav1.DeleteOptions{})
				})

				_, err = virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
				Expect(err).To(Not(HaveOccurred()))

				DeferCleanup(func() {
					// release the secret, in case the spec failed before doing it
					patch := []byte(`{"metadata":{"finalizers":null}}`)
					_, _ = virtualCluster.Client.CoreV1().Secrets("default").Patch(context.Background(), virtualSecret.Name, types.MergePatchType, patch, metav1.PatchOptions{})
				})

				By("deleting the secret, which stays terminating because of the finalizer")

				err = virtualCluster.Client.CoreV1().Secrets("default").Delete(ctx, virtualSecret.Name, metav1.DeleteOptions{})
				Expect(err).To(Not(HaveOccurred()))

				Eventually(func(g Gomega) {
					secret, err := virtualCluster.Client.CoreV1().Secrets("default").Get(ctx, virtualSecret.Name, metav1.GetOptions{})
					g.Expect(err).To(Not(HaveOccurred()))
					g.Expect(secret.DeletionTimestamp.IsZero()).To(BeFalse())
				}).
					WithTimeout(time.Minute).
					WithPolling(time.Second).
					Should(Succeed())

				if slices.Contains(tc.finalizers, "secret.k3k.io/finalizer") {
					// the syncer removes its finalizer when it handles the deletion, so the check below is only meaningful once it did
					By("waiting for the syncer to handle the deletion")
					Eventually(func(g Gomega) {
						secret, err := virtualCluster.Client.CoreV1().Secrets("default").Get(ctx, virtualSecret.Name, metav1.GetOptions{})
						g.Expect(err).To(Not(HaveOccurred()))
						g.Expect(secret.Finalizers).To(Not(ContainElement("secret.k3k.io/finalizer")))
					}).
						WithTimeout(time.Minute).
						WithPolling(time.Second).
						Should(Succeed())
				}

				By("checking that the unrelated host secret is kept")
				Consistently(func(g Gomega) {
					secret, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
					g.Expect(err).To(Not(HaveOccurred()))
					g.Expect(secret.DeletionTimestamp.IsZero()).To(BeTrue())
				}).
					WithTimeout(time.Second * 15).
					WithPolling(time.Second).
					Should(Succeed())
			})
		}

		It("deletes the host copy of a terminating secret whose finalizer was removed by a user", func() {
			ctx := GinkgoT().Context()

			updateSync(func(sync *v1beta1.SyncConfig) {
				sync.Secrets = v1beta1.SecretSyncConfig{
					Enabled:       true,
					LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}},
				}
			})

			virtualSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret-lost-finalizer",
					Namespace: "default",
					Labels:    map[string]string{"sync": "yes"},
				},
			}

			virtualSecret, err := virtualCluster.Client.CoreV1().Secrets("default").Create(ctx, virtualSecret, metav1.CreateOptions{})
			Expect(err).To(Not(HaveOccurred()))

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualSecret)

			patchSecret := func(patch string) {
				GinkgoHelper()

				_, err := virtualCluster.Client.CoreV1().Secrets("default").Patch(context.Background(), virtualSecret.Name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
				Expect(err).To(Not(HaveOccurred()))
			}

			DeferCleanup(func() {
				// release the secret, in case the spec failed before doing it
				_, _ = virtualCluster.Client.CoreV1().Secrets("default").Patch(context.Background(), virtualSecret.Name, types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
			})

			By("waiting for the secret to be synced to the host")
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(err).To(Not(HaveOccurred()))
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			// the secret doesn't match the selector anymore, so the syncer doesn't put its finalizer back
			By("replacing the finalizer of the syncer by another one, as a user could")
			patchSecret(`{"metadata":{"labels":{"sync":"no"},"finalizers":["e2e.k3k.io/hold"]}}`)

			By("deleting the secret, which stays terminating because of the other finalizer")

			err = virtualCluster.Client.CoreV1().Secrets("default").Delete(ctx, virtualSecret.Name, metav1.DeleteOptions{})
			Expect(err).To(Not(HaveOccurred()))

			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Secrets(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())

			By("releasing the secret")
			patchSecret(`{"metadata":{"finalizers":null}}`)

			Eventually(func(g Gomega) {
				_, err := virtualCluster.Client.CoreV1().Secrets("default").Get(ctx, virtualSecret.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})
	})

	When("the cluster is deleted", func() {
		BeforeAll(func() {
			ctx := context.Background()

			By("Deleting cluster")

			err := k8sClient.Delete(ctx, virtualCluster.Cluster)
			Expect(err).To(Not(HaveOccurred()))
		})

		It("will delete the ConfigMap from the host cluster", func() {
			ctx := context.Background()

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualConfigMap)

			// check that the ConfigMap is deleted from the host cluster
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().ConfigMaps(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})

		It("will delete the Service from the host cluster", func() {
			ctx := context.Background()

			hostTranslator := translate.NewHostTranslator(virtualCluster.Cluster)
			namespacedName := hostTranslator.NamespacedName(virtualService)

			// check that the Service is deleted from the host cluster
			Eventually(func(g Gomega) {
				_, err := k8s.CoreV1().Services(namespacedName.Namespace).Get(ctx, namespacedName.Name, metav1.GetOptions{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
			}).
				WithTimeout(time.Minute).
				WithPolling(time.Second).
				Should(Succeed())
		})
	})
})
