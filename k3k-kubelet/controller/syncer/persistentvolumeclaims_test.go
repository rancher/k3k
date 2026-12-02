package syncer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

func TestPVCReconcilerDeletionKeepsPVsItDidNotCreate(t *testing.T) {
	now := metav1.Now()

	tests := []struct {
		name     string
		pvLabels map[string]string
		pvExists bool
	}{
		{name: "PV created by the syncer is deleted", pvLabels: map[string]string{pseudoPVLabel: "true"}, pvExists: false},
		// the finalizer is writable by the users of the virtual cluster, so it can't prove that the PV is ours
		{name: "PV created by the user is kept", pvLabels: nil, pvExists: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			virtPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
				Name:              "data",
				Namespace:         virtualNamespace,
				DeletionTimestamp: &now,
				Finalizers:        []string{pvcFinalizerName},
			}}
			virtPV := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "data", Labels: tt.pvLabels}}

			reconciler := newPVCReconciler(t, newTestCluster(), virtPVC, virtPV)

			_, err := reconciler.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(virtPVC)})
			require.NoError(t, err)

			err = reconciler.VirtualClient.Get(t.Context(), client.ObjectKeyFromObject(virtPV), &corev1.PersistentVolume{})
			if tt.pvExists {
				assert.NoError(t, err)
			} else {
				assert.True(t, apierrors.IsNotFound(err), "expected the PV to be deleted, got: %v", err)
			}
		})
	}
}

func newPVCReconciler(t *testing.T, cluster *v1beta1.Cluster, virtualObjects ...client.Object) *PVCReconciler {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, v1beta1.AddToScheme(scheme))

	return &PVCReconciler{
		Context: &Context{
			VirtualClient: fake.NewClientBuilder().WithScheme(scheme).WithObjects(virtualObjects...).Build(),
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
