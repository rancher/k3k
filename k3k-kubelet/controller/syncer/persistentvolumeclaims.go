package syncer

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/component-helpers/storage/volume"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlruntimeclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
)

const (
	pvcControllerName = "pvc-syncer-controller"
	pvcFinalizerName  = "pvc.k3k.io/finalizer"
	pseudoPVLabel     = "pod.k3k.io/pseudoPV"
	// syncedPVUIDAnnotation is the annotation of the host PVC that records the UID of the virtual PV that the
	// syncer created for it, empty if the PV already existed. Only the syncer can write it, unlike the labels
	// and the finalizers of the virtual objects.
	syncedPVUIDAnnotation = translate.MetadataPrefix + "pv-uid"
)

// PVCReconciler syncs the PersistentVolumeClaims of the virtual cluster to the host cluster.
type PVCReconciler struct {
	*Context
}

// AddPVCSyncer adds persistentvolumeclaims syncer controller to k3k-kubelet
func AddPVCSyncer(ctx context.Context, virtMgr, hostMgr manager.Manager, clusterName, clusterNamespace string) error {
	reconciler := PVCReconciler{
		Context: &Context{
			ClusterName:      clusterName,
			ClusterNamespace: clusterNamespace,
			VirtualClient:    virtMgr.GetClient(),
			HostClient:       hostMgr.GetClient(),
			Translator: translate.ToHostTranslator{
				ClusterName:      clusterName,
				ClusterNamespace: clusterNamespace,
			},
		},
	}

	name := reconciler.Translator.TranslateName(clusterNamespace, pvcControllerName)

	return ctrl.NewControllerManagedBy(virtMgr).
		Named(name).
		For(&corev1.PersistentVolumeClaim{}).
		WithEventFilter(predicate.NewPredicateFuncs(reconciler.filterResources)).
		Complete(&reconciler)
}

func (r *PVCReconciler) filterResources(object ctrlruntimeclient.Object) bool {
	var cluster v1beta1.Cluster

	ctx := context.Background()

	if err := r.HostClient.Get(ctx, types.NamespacedName{Name: r.ClusterName, Namespace: r.ClusterNamespace}, &cluster); err != nil {
		return false
	}

	// check for pvc config
	syncConfig := controller.AppliedSync(&cluster).PersistentVolumeClaims

	return controller.FilterResources(ctx, object, syncConfig.Enabled, syncConfig.Selector, syncConfig.LabelSelector) //nolint:staticcheck
}

// Reconcile creates, updates or deletes the host PersistentVolumeClaim matching a virtual one.
func (r *PVCReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	log := ctrl.LoggerFrom(ctx).WithValues("cluster", r.ClusterName, "clusterNamespace", r.ClusterNamespace)
	ctx = ctrl.LoggerInto(ctx, log)

	var (
		virtPVC corev1.PersistentVolumeClaim
		cluster v1beta1.Cluster
	)

	if err := r.HostClient.Get(ctx, types.NamespacedName{Name: r.ClusterName, Namespace: r.ClusterNamespace}, &cluster); err != nil {
		return reconcile.Result{}, err
	}

	if err := r.VirtualClient.Get(ctx, req.NamespacedName, &virtPVC); err != nil {
		return reconcile.Result{}, ctrlruntimeclient.IgnoreNotFound(err)
	}

	syncedPVC := r.pvc(&virtPVC)
	if err := controllerutil.SetOwnerReference(&cluster, syncedPVC, r.HostClient.Scheme()); err != nil {
		return reconcile.Result{}, err
	}

	// handle deletion
	if !virtPVC.DeletionTimestamp.IsZero() {
		// the synced PVC is the proof that the PVC was synced, and so that the virtual PV with the same name
		// is the one made for it: the finalizer and the label are writable by the users of the virtual cluster
		hostPVC, err := r.syncedHostCopy(ctx, &virtPVC, syncedPVC)
		if err != nil {
			return reconcile.Result{}, err
		}

		if hostPVC != nil {
			// delete the PV first: if deleting the PVC fails, the PV is deleted at the next try
			if err := r.deleteSyncedVirtualPV(ctx, &virtPVC, hostPVC); err != nil {
				return reconcile.Result{}, err
			}

			if err := deleteChecked(ctx, r.HostClient, hostPVC); err != nil {
				return reconcile.Result{}, err
			}
		}

		// remove the finalizer after cleaning up the synced pvc
		if controllerutil.RemoveFinalizer(&virtPVC, pvcFinalizerName) {
			if err := r.VirtualClient.Update(ctx, &virtPVC); err != nil {
				return reconcile.Result{}, err
			}
		}

		return reconcile.Result{}, nil
	}

	// Add finalizer if it does not exist
	if controllerutil.AddFinalizer(&virtPVC, pvcFinalizerName) {
		if err := r.VirtualClient.Update(ctx, &virtPVC); err != nil {
			return reconcile.Result{}, err
		}
	}

	var currentHostPVC corev1.PersistentVolumeClaim

	err := r.HostClient.Get(ctx, ctrlruntimeclient.ObjectKeyFromObject(syncedPVC), &currentHostPVC)
	if err == nil {
		log.V(1).Info("persistent volume claim already exist in the host cluster")
	}

	if !apierrors.IsNotFound(err) {
		return reconcile.Result{}, err
	}

	// create the pvc on host
	log.Info("creating the persistent volume claim for the first time in the host cluster")

	// note that we dont need to update the PVC on the host cluster, only syncing the PVC to allow being
	// handled by the host cluster.
	if err := r.HostClient.Create(ctx, syncedPVC); err != nil && !apierrors.IsAlreadyExists(err) {
		return reconcile.Result{}, err
	}

	// Creating a virtual PV to bound the existing PVC in the virtual cluster - needed for scheduling of
	// the consumer pods
	return reconcile.Result{}, r.createVirtualPersistentVolume(ctx, virtPVC, syncedPVC)
}

// deleteSyncedVirtualPV deletes the virtual PV that the syncer created for the PVC, if it exists. The PV with
// the same name could also belong to the users of the virtual cluster, and is kept in that case.
//
// The PV is the one that the syncer created if its UID is the one recorded on the host PVC. The host PVCs synced
// by the older versions have no record, for them the label that the syncer sets on its PVs is all there is.
func (r *PVCReconciler) deleteSyncedVirtualPV(ctx context.Context, pvc *corev1.PersistentVolumeClaim, hostPVC ctrlruntimeclient.Object) error {
	var pv corev1.PersistentVolume

	if err := r.VirtualClient.Get(ctx, types.NamespacedName{Name: pvc.Name}, &pv); err != nil {
		return ctrlruntimeclient.IgnoreNotFound(err)
	}

	if recorded, hasRecord := hostPVC.GetAnnotations()[syncedPVUIDAnnotation]; hasRecord {
		if recorded == "" || recorded != string(pv.UID) {
			return nil
		}
	} else if pv.Labels[pseudoPVLabel] != "true" {
		return nil
	}

	return deleteChecked(ctx, r.VirtualClient, &pv)
}

// recordCreatedPV records on the host PVC the UID of the virtual PV that the syncer created for it, which is empty
// if the PV already existed.
func (r *PVCReconciler) recordCreatedPV(ctx context.Context, hostPVC *corev1.PersistentVolumeClaim, uid types.UID) error {
	orig := hostPVC.DeepCopy()

	if hostPVC.Annotations == nil {
		hostPVC.Annotations = map[string]string{}
	}

	hostPVC.Annotations[syncedPVUIDAnnotation] = string(uid)

	return r.HostClient.Patch(ctx, hostPVC, ctrlruntimeclient.MergeFrom(orig))
}

func (r *PVCReconciler) pvc(obj *corev1.PersistentVolumeClaim) *corev1.PersistentVolumeClaim {
	hostPVC := obj.DeepCopy()
	r.Translator.TranslateTo(hostPVC)

	return hostPVC
}

func (r *PVCReconciler) createVirtualPersistentVolume(ctx context.Context, pvc corev1.PersistentVolumeClaim, hostPVC *corev1.PersistentVolumeClaim) error {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Creating virtual PersistentVolume")

	pv := newPersistentVolume(&pvc)

	// a PV with this name could already exist, if the users of the virtual cluster made it: it is used as is, but
	// the syncer didn't create it, and must not delete it later
	var createdPVUID types.UID

	err := r.VirtualClient.Create(ctx, pv)
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}

	if err == nil {
		createdPVUID = pv.UID
	}

	// record which PV the syncer created on the host PVC, that the users of the virtual cluster can't write
	if err := r.recordCreatedPV(ctx, hostPVC, createdPVUID); err != nil {
		return err
	}

	orig := pv.DeepCopy()
	pv.Status = corev1.PersistentVolumeStatus{
		Phase: corev1.VolumeBound,
	}

	if err := r.VirtualClient.Status().Patch(ctx, pv, ctrlruntimeclient.MergeFrom(orig)); err != nil {
		return err
	}

	log.V(1).Info("Patch the status of PersistentVolumeClaim to Bound")

	pvcPatch := pvc.DeepCopy()
	if pvcPatch.Annotations == nil {
		pvcPatch.Annotations = make(map[string]string)
	}

	pvcPatch.Annotations[volume.AnnBoundByController] = "yes"
	pvcPatch.Annotations[volume.AnnBindCompleted] = "yes"
	pvcPatch.Spec.VolumeName = pv.Name

	// Update spec to set the volumeName binding
	if err := r.VirtualClient.Update(ctx, pvcPatch); err != nil {
		return err
	}

	pvcPatch.Status.Phase = corev1.ClaimBound
	pvcPatch.Status.AccessModes = pvcPatch.Spec.AccessModes

	return r.VirtualClient.Status().Update(ctx, pvcPatch)
}

func newPersistentVolume(obj *corev1.PersistentVolumeClaim) *corev1.PersistentVolume {
	var storageClass string

	if obj.Spec.StorageClassName != nil {
		storageClass = *obj.Spec.StorageClassName
	}

	return &corev1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{
			Name: obj.Name,
			Labels: map[string]string{
				pseudoPVLabel: "true",
			},
			Annotations: map[string]string{
				volume.AnnBoundByController:      "true",
				volume.AnnDynamicallyProvisioned: "k3k-kubelet",
			},
		},
		TypeMeta: metav1.TypeMeta{
			Kind:       "PersistentVolume",
			APIVersion: "v1",
		},
		Spec: corev1.PersistentVolumeSpec{
			PersistentVolumeSource: corev1.PersistentVolumeSource{
				FlexVolume: &corev1.FlexPersistentVolumeSource{
					Driver: "pseudopv",
				},
			},
			StorageClassName:              storageClass,
			VolumeMode:                    obj.Spec.VolumeMode,
			PersistentVolumeReclaimPolicy: corev1.PersistentVolumeReclaimDelete,
			AccessModes:                   obj.Spec.AccessModes,
			Capacity:                      obj.Spec.Resources.Requests,
			ClaimRef: &corev1.ObjectReference{
				APIVersion:      obj.APIVersion,
				UID:             obj.UID,
				ResourceVersion: obj.ResourceVersion,
				Kind:            obj.Kind,
				Namespace:       obj.Namespace,
				Name:            obj.Name,
			},
		},
	}
}
