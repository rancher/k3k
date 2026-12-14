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
		want        bool
	}{
		{name: "matching", labels: map[string]string{"sync": "yes"}, want: true},
		{name: "not matching", labels: map[string]string{"sync": "no"}, want: false},
		// the deletion is always processed to clean up the host copy, whatever the selector says
		{name: "terminating and not matching", labels: map[string]string{"sync": "no"}, terminating: true, want: true},
		{name: "terminating and matching", labels: map[string]string{"sync": "yes"}, terminating: true, want: true},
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

			assert.Equal(t, tt.want, reconciler.filterResources(pvc))
		})
	}
}

func TestPVCReconcilerDeletionKeepsPVsItDidNotCreate(t *testing.T) {
	now := metav1.Now()

	const (
		noHostPVC        = "none"
		syncedHostPVC    = "synced"
		unrelatedHostPVC = "unrelated"
	)

	tests := []struct {
		name        string
		hostPVC     string
		pvLabels    map[string]string
		wantPV      bool
		wantHostPVC bool
	}{
		{name: "PV created by the syncer is deleted", hostPVC: syncedHostPVC, pvLabels: map[string]string{pseudoPVLabel: "true"}, wantPV: false, wantHostPVC: false},
		{name: "PV created by the user is kept", hostPVC: syncedHostPVC, pvLabels: nil, wantPV: true, wantHostPVC: false},
		// the finalizer and the label are writable by the users of the virtual cluster, so they can't prove that the
		// PVC was synced and that the PV is ours: the host PVC, which they can't write, does
		{name: "PV with the label is kept if the PVC was never synced", hostPVC: noHostPVC, pvLabels: map[string]string{pseudoPVLabel: "true"}, wantPV: true},
		{name: "PV with the label and an unrelated host PVC are kept", hostPVC: unrelatedHostPVC, pvLabels: map[string]string{pseudoPVLabel: "true"}, wantPV: true, wantHostPVC: true},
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

			hostPVC := reconciler.pvc(virtPVC)

			switch tt.hostPVC {
			case syncedHostPVC:
				require.NoError(t, reconciler.HostClient.Create(t.Context(), hostPVC))
			case unrelatedHostPVC:
				unrelated := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: hostPVC.Name, Namespace: hostPVC.Namespace}}
				require.NoError(t, reconciler.HostClient.Create(t.Context(), unrelated))
			default:
				// no host PVC
			}

			_, err := reconciler.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(virtPVC)})
			require.NoError(t, err)

			err = reconciler.VirtualClient.Get(t.Context(), client.ObjectKeyFromObject(virtPV), &corev1.PersistentVolume{})
			assert.Equal(t, tt.wantPV, err == nil, "unexpected state of the virtual PV, got: %v", err)

			if tt.hostPVC != noHostPVC {
				err = reconciler.HostClient.Get(t.Context(), client.ObjectKeyFromObject(hostPVC), &corev1.PersistentVolumeClaim{})
				assert.Equal(t, tt.wantHostPVC, err == nil, "unexpected state of the host PVC, got: %v", err)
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
