package cmds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func TestDeleteMissingCluster(t *testing.T) {
	scheme := newTestScheme(t)

	appCtx := &AppContext{Client: fake.NewClientBuilder().WithScheme(scheme).Build()}
	err := clusterDelete(appCtx)(&cobra.Command{}, []string{"missing"})

	require.EqualError(t, err, `cluster "missing" not found in namespace "k3k-missing"`)
}

func Test_resolveClusterArg(t *testing.T) {
	tests := []struct {
		name          string
		flagNamespace string
		arg           string
		wantNamespace string
		wantName      string
		wantErr       bool
	}{
		{
			name:          "bare name defaults to k3k-<name>",
			arg:           "mycluster",
			wantNamespace: "k3k-mycluster",
			wantName:      "mycluster",
		},
		{
			name:          "bare name respects the namespace flag",
			flagNamespace: "custom",
			arg:           "mycluster",
			wantNamespace: "custom",
			wantName:      "mycluster",
		},
		{
			name:          "namespace/name form is split",
			arg:           "k3k-foo/mycluster",
			wantNamespace: "k3k-foo",
			wantName:      "mycluster",
		},
		{
			name:          "namespace/name matching the flag is accepted",
			flagNamespace: "k3k-foo",
			arg:           "k3k-foo/mycluster",
			wantNamespace: "k3k-foo",
			wantName:      "mycluster",
		},
		{
			name:          "namespace/name conflicting with the flag errors",
			flagNamespace: "bar",
			arg:           "k3k-foo/mycluster",
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			appCtx := &AppContext{namespace: tt.flagNamespace}

			namespace, name, err := resolveClusterArg(appCtx, tt.arg)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, tt.wantNamespace, namespace)
			assert.Equal(t, tt.wantName, name)
		})
	}
}

// TestDeletePrunesTheKubeconfigContext checks that deleting a cluster removes its context
// from the kubeconfig of the user, without touching the other entries.
func TestDeletePrunesTheKubeconfigContext(t *testing.T) {
	scheme := newTestScheme(t)

	cluster := &v1beta1.Cluster{
		ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "k3k-foo"},
	}

	existing := newTestConfig("prod", "https://prod:6443")
	existing.CurrentContext = "prod"
	existing.Clusters["k3k-foo/foo"] = clientcmdapi.NewCluster()
	existing.AuthInfos["k3k-foo/foo"] = clientcmdapi.NewAuthInfo()
	existing.Contexts["k3k-foo/foo"] = clientcmdapi.NewContext()

	path := writeTestConfig(t, existing)

	appCtx := &AppContext{
		Kubeconfig: path,
		Client:     fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build(),
	}

	require.NoError(t, clusterDelete(appCtx)(&cobra.Command{}, []string{"k3k-foo/foo"}))

	config, err := clientcmd.LoadFromFile(path)
	require.NoError(t, err)

	assert.NotContains(t, config.Contexts, "k3k-foo/foo")
	assert.Contains(t, config.Contexts, "prod")
	assert.Equal(t, "prod", config.CurrentContext)
}

func TestDeleteAllPrunesTheKubeconfigContexts(t *testing.T) {
	scheme := newTestScheme(t)

	existing := newTestConfig("prod", "https://prod:6443")
	objs := []client.Object{}

	for _, name := range []string{"foo", "bar"} {
		objs = append(objs, &v1beta1.Cluster{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "myns"},
		})

		existing.Clusters["myns/"+name] = clientcmdapi.NewCluster()
		existing.AuthInfos["myns/"+name] = clientcmdapi.NewAuthInfo()
		existing.Contexts["myns/"+name] = clientcmdapi.NewContext()
	}

	path := writeTestConfig(t, existing)

	appCtx := &AppContext{
		Kubeconfig: path,
		namespace:  "myns",
		Client:     fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build(),
	}

	deleteAll = true
	defer func() { deleteAll = false }()

	require.NoError(t, clusterDelete(appCtx)(&cobra.Command{}, nil))

	config, err := clientcmd.LoadFromFile(path)
	require.NoError(t, err)

	assert.Len(t, config.Contexts, 1)
	assert.Contains(t, config.Contexts, "prod")
}

// TestDeleteWithoutKubeconfig checks that a missing kubeconfig does not fail the deletion.
func TestDeleteWithoutKubeconfig(t *testing.T) {
	scheme := newTestScheme(t)

	cluster := &v1beta1.Cluster{
		ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "k3k-foo"},
	}

	path := filepath.Join(t.TempDir(), "missing")

	appCtx := &AppContext{
		Kubeconfig: path,
		Client:     fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build(),
	}

	require.NoError(t, clusterDelete(appCtx)(&cobra.Command{}, []string{"k3k-foo/foo"}))

	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err))
}

// newTestConfig returns a single cluster kubeconfig keyed by name.
func newTestConfig(name, server string) *clientcmdapi.Config {
	cluster := clientcmdapi.NewCluster()
	cluster.Server = server

	context := clientcmdapi.NewContext()
	context.Cluster = name
	context.AuthInfo = name

	config := clientcmdapi.NewConfig()
	config.Clusters[name] = cluster
	config.AuthInfos[name] = clientcmdapi.NewAuthInfo()
	config.Contexts[name] = context
	config.CurrentContext = name

	return config
}

// writeTestConfig writes config to a temporary file, returning its path.
func writeTestConfig(t *testing.T, config *clientcmdapi.Config) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, clientcmd.WriteToFile(*config, path))

	return path
}

// newTestScheme builds the scheme used by the delete action, which also removes the
// PersistentVolumeClaims of the cluster.
func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()
	require.NoError(t, v1beta1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

	return scheme
}

func TestDeleteClusterKeepData(t *testing.T) {
	scheme := newTestScheme(t)

	cluster := &v1beta1.Cluster{ObjectMeta: metav1.ObjectMeta{Name: "kd", Namespace: "k3k-kd", UID: "cluster-uid"}}

	newPVC := func(name string, labels map[string]string) *corev1.PersistentVolumeClaim {
		return &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: cluster.Namespace,
				Labels:    labels,
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion: v1beta1.SchemeGroupVersion.String(),
					Kind:       "Cluster",
					Name:       cluster.Name,
					UID:        cluster.UID,
					Controller: ptrTo(true),
				}},
			},
		}
	}

	serverLabels := map[string]string{"cluster": "kd", "role": "server"}

	for _, keep := range []bool{true, false} {
		t.Run(fmt.Sprintf("keepData=%t", keep), func(t *testing.T) {
			keepData = keep

			t.Cleanup(func() { keepData = false })

			c := fake.NewClientBuilder().WithScheme(scheme).
				WithObjects(cluster.DeepCopy(), newPVC("server-0", serverLabels), newPVC("other", map[string]string{"cluster": "other"})).
				Build()

			require.NoError(t, deleteCluster(t.Context(), c, cluster.DeepCopy()))

			var pvc corev1.PersistentVolumeClaim

			err := c.Get(t.Context(), client.ObjectKey{Namespace: cluster.Namespace, Name: "server-0"}, &pvc)
			if !keep {
				require.True(t, apierrors.IsNotFound(err))
				return
			}

			require.NoError(t, err)
			assert.Empty(t, pvc.OwnerReferences, "server PVC must be detached from the cluster")

			// unrelated PVCs are left untouched
			require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: cluster.Namespace, Name: "other"}, &pvc))
			assert.Len(t, pvc.OwnerReferences, 1)
		})
	}
}

func TestDeleteClusterReturnsPVCErrors(t *testing.T) {
	scheme := newTestScheme(t)
	sentinel := errors.New("boom")

	tests := []struct {
		name     string
		keepData bool
		funcs    interceptor.Funcs
	}{
		{
			name: "DeleteAllOf fails",
			funcs: interceptor.Funcs{
				DeleteAllOf: func(context.Context, client.WithWatch, client.Object, ...client.DeleteAllOfOption) error {
					return sentinel
				},
			},
		},
		{
			name:     "keepData and listing PVCs fails",
			keepData: true,
			funcs: interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if _, ok := list.(*corev1.PersistentVolumeClaimList); ok {
						return sentinel
					}

					return c.List(ctx, list, opts...)
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keepData = tt.keepData

			t.Cleanup(func() { keepData = false })

			cluster := &v1beta1.Cluster{ObjectMeta: metav1.ObjectMeta{Name: "kd", Namespace: "k3k-kd"}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster.DeepCopy()).WithInterceptorFuncs(tt.funcs).Build()

			err := deleteCluster(t.Context(), c, cluster.DeepCopy())

			require.ErrorIs(t, err, sentinel)
			require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(cluster), &v1beta1.Cluster{}), "cluster must not be deleted")
		})
	}
}

func ptrTo[T any](v T) *T { return &v }
