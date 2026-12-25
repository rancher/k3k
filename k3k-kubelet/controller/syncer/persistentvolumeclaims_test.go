package syncer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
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
		name string
		// hostPVC is the state of the host copy of the PVC
		hostPVC string
		// recordedPV is the UID of the PV that is recorded on the host PVC, nil if there is no record
		recordedPV *string
		pvLabels   map[string]string
		pvUID      types.UID

		wantPV      bool
		wantHostPVC bool
	}{
		// the host PVCs of the older versions have no record of the PV, the label is all there is
		{name: "PV with the label is deleted if there is no record", hostPVC: syncedHostPVC, pvLabels: map[string]string{pseudoPVLabel: "true"}, wantPV: false, wantHostPVC: false},
		{name: "PV without the label is kept if there is no record", hostPVC: syncedHostPVC, pvLabels: nil, wantPV: true, wantHostPVC: false},
		{name: "PV recorded on the host PVC is deleted", hostPVC: syncedHostPVC, recordedPV: new("pv-uid"), pvLabels: map[string]string{pseudoPVLabel: "true"}, pvUID: "pv-uid", wantPV: false, wantHostPVC: false},
		// the label is writable by the users of the virtual cluster: only the PV that the syncer recorded is its own
		{name: "PV with the label but another UID than the recorded one is kept", hostPVC: syncedHostPVC, recordedPV: new("pv-uid"), pvLabels: map[string]string{pseudoPVLabel: "true"}, pvUID: "other-uid", wantPV: true, wantHostPVC: false},
		{name: "PV that already existed when the PVC was synced is kept", hostPVC: syncedHostPVC, recordedPV: new(""), pvLabels: map[string]string{pseudoPVLabel: "true"}, pvUID: "user-uid", wantPV: true, wantHostPVC: false},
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
			virtPV := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "data", Labels: tt.pvLabels, UID: tt.pvUID}}

			reconciler := newPVCReconciler(t, newTestCluster(), virtPVC, virtPV)

			hostPVC := reconciler.pvc(virtPVC)

			switch tt.hostPVC {
			case syncedHostPVC:
				if tt.recordedPV != nil {
					hostPVC.Annotations[syncedPVUIDAnnotation] = *tt.recordedPV
				}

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

func TestPVCReconcilerRecordsThePVItCreatedOnTheHostPVC(t *testing.T) {
	tests := []struct {
		name       string
		existingPV *corev1.PersistentVolume
		// wantRecord is the UID of the PV recorded on the host PVC, empty if the PV was not created by the syncer
		wantRecord string
	}{
		{name: "PV created by the syncer is recorded", wantRecord: "created-pv-uid"},
		{
			name:       "PV that already existed is recorded as not created by the syncer",
			existingPV: &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "data", UID: "user-uid", Labels: map[string]string{pseudoPVLabel: "true"}}},
			wantRecord: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			virtPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data", Namespace: virtualNamespace}}
			objects := []client.Object{virtPVC}

			if tt.existingPV != nil {
				objects = append(objects, tt.existingPV)
			}

			reconciler := newPVCReconcilerAssigningPVUIDs(t, "created-pv-uid", objects...)

			_, err := reconciler.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(virtPVC)})
			require.NoError(t, err)

			var hostPVC corev1.PersistentVolumeClaim
			require.NoError(t, reconciler.HostClient.Get(t.Context(), client.ObjectKeyFromObject(reconciler.pvc(virtPVC)), &hostPVC))

			record, recorded := hostPVC.Annotations[syncedPVUIDAnnotation]
			assert.True(t, recorded, "the host PVC has no record of the PV")
			assert.Equal(t, tt.wantRecord, record)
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

// newPVCReconcilerAssigningPVUIDs is a PVC reconciler whose virtual client gives a UID to the PVs it creates,
// as the API server does.
func newPVCReconcilerAssigningPVUIDs(t *testing.T, uid types.UID, virtualObjects ...client.Object) *PVCReconciler {
	t.Helper()

	reconciler := newPVCReconciler(t, newTestCluster())

	reconciler.VirtualClient = fake.NewClientBuilder().
		WithScheme(reconciler.VirtualClient.Scheme()).
		WithObjects(virtualObjects...).
		WithStatusSubresource(&corev1.PersistentVolume{}, &corev1.PersistentVolumeClaim{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, isPV := obj.(*corev1.PersistentVolume); isPV {
					obj.SetUID(uid)
				}

				return c.Create(ctx, obj, opts...)
			},
		}).
		Build()

	return reconciler
}
