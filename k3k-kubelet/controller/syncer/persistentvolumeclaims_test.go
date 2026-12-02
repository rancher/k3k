package syncer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func TestPVCFilterResources(t *testing.T) {
	now := metav1.Now()

	tests := []struct {
		name        string
		labels      map[string]string
		terminating bool
		finalizer   bool
		want        bool
	}{
		{name: "matching", labels: map[string]string{"sync": "yes"}, want: true},
		{name: "not matching", labels: map[string]string{"sync": "no"}, want: false},
		{name: "terminating synced and not matching", labels: map[string]string{"sync": "no"}, terminating: true, finalizer: true, want: true},
		// Reconcile deletes the same-name virtual PV on deletion, which must not happen for a PVC we never synced
		{name: "terminating never synced and not matching", labels: map[string]string{"sync": "no"}, terminating: true, want: false},
		{name: "terminating never synced and matching", labels: map[string]string{"sync": "yes"}, terminating: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cluster := newTestCluster(func(c *v1beta1.Cluster) {
				c.Spec.Sync.PersistentVolumeClaims = v1beta1.PersistentVolumeClaimSyncConfig{
					Enabled:       true,
					LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"sync": "yes"}},
				}
			})
			reconciler := newPVCReconciler(t, cluster)

			pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data", Labels: tt.labels}}
			if tt.terminating {
				pvc.DeletionTimestamp = &now
			}

			if tt.finalizer {
				pvc.Finalizers = []string{pvcFinalizerName}
			}

			assert.Equal(t, tt.want, reconciler.filterResources(pvc))
		})
	}
}

func newPVCReconciler(t *testing.T, cluster *v1beta1.Cluster) *PVCReconciler {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, v1beta1.AddToScheme(scheme))

	return &PVCReconciler{
		Context: &Context{
			VirtualClient: fake.NewClientBuilder().WithScheme(scheme).Build(),
			HostClient:    fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build(),
			Translator: translate.ToHostTranslator{
				ClusterName:      testClusterName,
				ClusterNamespace: testClusterNamespace,
			},
			ClusterName:      testClusterName,
			ClusterNamespace: testClusterNamespace,
		},
	}
}
