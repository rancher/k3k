package syncer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/k3k-kubelet/translate"
)

// The finalizers of the virtual objects can be written by the users of the virtual cluster, so a terminating
// virtual object with the finalizer of a syncer was not necessarily synced. If it was not, the host object with
// its translated name belongs to someone else and must be kept.
func TestReconcilersKeepUnrelatedHostObjectOnDeletion(t *testing.T) {
	tests := map[string]func(t *testing.T) deletionScenario{
		"secret": func(t *testing.T) deletionScenario {
			virtual := terminating(&corev1.Secret{ObjectMeta: objectMeta("web")}, secretFinalizerName)
			c := newSyncerContext(t, virtual)

			return deletionScenario{
				reconciler: &SecretSyncer{Context: c},
				virtual:    virtual,
				hostClient: c.HostClient, virtualClient: c.VirtualClient,
				unrelated: &corev1.Secret{ObjectMeta: hostObjectMeta("web")},
			}
		},
		"configmap": func(t *testing.T) deletionScenario {
			virtual := terminating(&corev1.ConfigMap{ObjectMeta: objectMeta("web")}, configMapFinalizerName)
			c := newSyncerContext(t, virtual)

			return deletionScenario{
				reconciler: &ConfigMapSyncer{Context: c},
				virtual:    virtual,
				hostClient: c.HostClient, virtualClient: c.VirtualClient,
				unrelated: &corev1.ConfigMap{ObjectMeta: hostObjectMeta("web")},
			}
		},
		"service": func(t *testing.T) deletionScenario {
			virtual := terminating(&corev1.Service{ObjectMeta: objectMeta("web")}, serviceFinalizerName)
			r := newServiceReconciler(t, newTestCluster(), []client.Object{virtual})

			return deletionScenario{
				reconciler: r,
				virtual:    virtual,
				hostClient: r.HostClient, virtualClient: r.VirtualClient,
				unrelated: &corev1.Service{ObjectMeta: hostObjectMeta("web")},
			}
		},
		"ingress": func(t *testing.T) deletionScenario {
			virtual := terminating(&networkingv1.Ingress{ObjectMeta: objectMeta("web")}, ingressFinalizerName)
			r := newIngressReconciler(t, newTestCluster(), []client.Object{virtual})

			return deletionScenario{
				reconciler: r,
				virtual:    virtual,
				hostClient: r.HostClient, virtualClient: r.VirtualClient,
				unrelated: &networkingv1.Ingress{ObjectMeta: hostObjectMeta("web")},
			}
		},
		"endpointslice": func(t *testing.T) deletionScenario {
			virtual := terminating(&discoveryv1.EndpointSlice{ObjectMeta: objectMeta("web")}, endpointSliceFinalizerName)
			r := newEndpointSliceReconciler(t, newTestCluster(), []client.Object{virtual})

			return deletionScenario{
				reconciler: r,
				virtual:    virtual,
				hostClient: r.HostClient, virtualClient: r.VirtualClient,
				unrelated: &discoveryv1.EndpointSlice{ObjectMeta: hostObjectMeta("web")},
			}
		},
		"priorityclass": func(t *testing.T) deletionScenario {
			virtual := terminating(&schedulingv1.PriorityClass{ObjectMeta: metav1.ObjectMeta{Name: "web"}}, priorityClassFinalizerName)
			r := newPriorityClassSyncer(t, newTestCluster(), []client.Object{virtual})

			return deletionScenario{
				reconciler: r,
				virtual:    virtual,
				hostClient: r.HostClient, virtualClient: r.VirtualClient,
				unrelated: &schedulingv1.PriorityClass{ObjectMeta: hostClusterScopedObjectMeta("web")},
			}
		},
		"persistentvolumeclaim": func(t *testing.T) deletionScenario {
			virtual := terminating(&corev1.PersistentVolumeClaim{ObjectMeta: objectMeta("web")}, pvcFinalizerName)
			r := newPVCReconciler(t, newTestCluster(), virtual)

			return deletionScenario{
				reconciler: r,
				virtual:    virtual,
				hostClient: r.HostClient, virtualClient: r.VirtualClient,
				unrelated: &corev1.PersistentVolumeClaim{ObjectMeta: hostObjectMeta("web")},
			}
		},
	}

	for name, newScenario := range tests {
		t.Run(name, func(t *testing.T) {
			scenario := newScenario(t)

			require.NoError(t, scenario.hostClient.Create(t.Context(), scenario.unrelated))

			_, err := scenario.reconciler.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(scenario.virtual)})
			require.NoError(t, err)

			err = scenario.hostClient.Get(t.Context(), client.ObjectKeyFromObject(scenario.unrelated), scenario.unrelated)
			assert.NoError(t, err, "the unrelated host object was deleted")

			// the fake client removes the object once the last finalizer is gone
			err = scenario.virtualClient.Get(t.Context(), client.ObjectKeyFromObject(scenario.virtual), scenario.virtual)
			assert.True(t, apierrors.IsNotFound(err), "expected the finalizer to be removed, got: %v", err)
		})
	}
}

type deletionScenario struct {
	reconciler    reconcile.Reconciler
	hostClient    client.Client
	virtualClient client.Client
	virtual       client.Object
	unrelated     client.Object
}

func hostClusterScopedObjectMeta(name string) metav1.ObjectMeta {
	translator := translate.ToHostTranslator{ClusterName: testClusterName, ClusterNamespace: testClusterNamespace}

	return metav1.ObjectMeta{Name: translator.TranslateName("", name), Namespace: testClusterNamespace}
}

func objectMeta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: virtualNamespace}
}

// hostObjectMeta is the metadata of a host object with the translated name of the virtual object, but
// without the markers of the synced objects.
func hostObjectMeta(name string) metav1.ObjectMeta {
	translator := translate.ToHostTranslator{ClusterName: testClusterName, ClusterNamespace: testClusterNamespace}

	return metav1.ObjectMeta{Name: translator.TranslateName(virtualNamespace, name), Namespace: testClusterNamespace}
}

func terminating[T client.Object](object T, finalizer string) T {
	now := metav1.Now()
	object.SetDeletionTimestamp(&now)
	object.SetFinalizers([]string{finalizer})

	return object
}
