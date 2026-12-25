package syncer

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	"github.com/rancher/k3k/k3k-kubelet/translate"
	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func TestDeleteHostCopy(t *testing.T) {
	t.Run("deletes the host copy of the virtual object", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)
		host := translatedSecret(syncer, virtual)
		require.NoError(t, syncer.HostClient.Create(t.Context(), host))

		require.NoError(t, syncer.deleteHostCopy(t.Context(), virtual, host))

		assert.True(t, hostSecretIsGone(t, syncer, host))
	})

	t.Run("keeps a host object with the same name that is not a copy of the virtual object", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)
		synced := translatedSecret(syncer, virtual)
		unrelated := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: synced.Name, Namespace: synced.Namespace}}
		require.NoError(t, syncer.HostClient.Create(t.Context(), unrelated))

		require.NoError(t, syncer.deleteHostCopy(t.Context(), virtual, synced))

		assert.False(t, hostSecretIsGone(t, syncer, unrelated))
	})

	t.Run("keeps a host object that is a copy of another virtual object", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)
		synced := translatedSecret(syncer, virtual)
		// same name, but the markers say it was synced from another object
		other := translatedSecret(syncer, newVirtualSecret("db"))
		other.Name = synced.Name
		require.NoError(t, syncer.HostClient.Create(t.Context(), other))

		require.NoError(t, syncer.deleteHostCopy(t.Context(), virtual, synced))

		assert.False(t, hostSecretIsGone(t, syncer, other))
	})

	t.Run("succeeds when there is no host copy", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)

		require.NoError(t, syncer.deleteHostCopy(t.Context(), virtual, translatedSecret(syncer, virtual)))
	})
}

func TestDeleteHostCopyOnlyDeletesTheObjectItChecked(t *testing.T) {
	t.Run("deletes with the UID of the host copy as a precondition", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)
		host := translatedSecret(syncer, virtual)
		host.UID = "host-uid"
		require.NoError(t, syncer.HostClient.Create(t.Context(), host))

		var deleted []client.DeleteOption

		syncer.HostClient = hostClientRecordingDeletes(t, syncer, &deleted, nil)

		require.NoError(t, syncer.deleteHostCopy(t.Context(), virtual, host))

		assert.Equal(t, types.UID("host-uid"), uidPrecondition(t, deleted))
	})

	t.Run("returns the error when the host copy was replaced in the meantime", func(t *testing.T) {
		virtual := newVirtualSecret("web")
		syncer := newSyncerContext(t)
		host := translatedSecret(syncer, virtual)
		host.UID = "host-uid"
		require.NoError(t, syncer.HostClient.Create(t.Context(), host))

		// what the API server says when the UID of the precondition is not the one of the object
		preconditionFailed := apierrors.NewConflict(schema.GroupResource{Resource: "secrets"}, host.Name, errors.New("UID in precondition does not match"))
		syncer.HostClient = hostClientRecordingDeletes(t, syncer, new([]client.DeleteOption), preconditionFailed)

		err := syncer.deleteHostCopy(t.Context(), virtual, host)

		assert.True(t, apierrors.IsConflict(err), "expected the error to be returned so that the deletion is retried, got: %v", err)
		assert.False(t, hostSecretIsGone(t, syncer, host))
	})
}

func newVirtualSecret(name string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: virtualNamespace}}
}

func newSyncerContext(t *testing.T, virtualObjects ...client.Object) *Context {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, v1beta1.AddToScheme(scheme))

	return &Context{
		VirtualClient: fake.NewClientBuilder().WithScheme(scheme).WithObjects(virtualObjects...).Build(),
		HostClient:    fake.NewClientBuilder().WithScheme(scheme).WithObjects(newTestCluster()).Build(),
		Translator: translate.ToHostTranslator{
			ClusterName:      testClusterName,
			ClusterNamespace: testClusterNamespace,
		},
		ClusterName:      testClusterName,
		ClusterNamespace: testClusterNamespace,
	}
}

func translatedSecret(syncer *Context, virtual *corev1.Secret) *corev1.Secret {
	host := virtual.DeepCopy()
	syncer.Translator.TranslateTo(host)

	return host
}

func hostSecretIsGone(t *testing.T, syncer *Context, host *corev1.Secret) bool {
	t.Helper()

	err := syncer.HostClient.Get(t.Context(), client.ObjectKeyFromObject(host), &corev1.Secret{})

	return apierrors.IsNotFound(err)
}

// hostClientRecordingDeletes is the host client of the syncer, but it records the options of the deletes and
// fails them with deleteErr if it is not nil.
func hostClientRecordingDeletes(t *testing.T, syncer *Context, recorded *[]client.DeleteOption, deleteErr error) client.Client {
	t.Helper()

	objects := &corev1.SecretList{}
	require.NoError(t, syncer.HostClient.List(t.Context(), objects))

	existing := make([]client.Object, 0, len(objects.Items)+1)
	for i := range objects.Items {
		objects.Items[i].ResourceVersion = ""
		existing = append(existing, &objects.Items[i])
	}

	existing = append(existing, newTestCluster())

	return fake.NewClientBuilder().
		WithScheme(syncer.HostClient.Scheme()).
		WithObjects(existing...).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				*recorded = opts

				if deleteErr != nil {
					return deleteErr
				}

				return c.Delete(ctx, obj, opts...)
			},
		}).
		Build()
}

func uidPrecondition(t *testing.T, options []client.DeleteOption) types.UID {
	t.Helper()

	deleteOptions := &client.DeleteOptions{}
	deleteOptions.ApplyOptions(options)

	require.NotNil(t, deleteOptions.Preconditions, "the delete has no preconditions")
	require.NotNil(t, deleteOptions.Preconditions.UID, "the delete has no UID precondition")

	return *deleteOptions.Preconditions.UID
}
