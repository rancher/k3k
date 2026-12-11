package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func Test_buildAddonsVolumes(t *testing.T) {
	addonSecret := func(namespace string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "my-addon", Namespace: namespace},
			Data:       map[string][]byte{"addon.yaml": []byte("kind: ConfigMap")},
		}
	}

	tests := map[string]struct {
		objs         []client.Object
		addon        v1beta1.Addon
		wantNotFound bool
	}{
		"Secret in the cluster namespace": {
			objs:  []client.Object{addonSecret("test-namespace")},
			addon: v1beta1.Addon{SecretRef: "my-addon"},
		},
		"Secret in another namespace is not read": {
			objs:         []client.Object{addonSecret("other-namespace")},
			addon:        v1beta1.Addon{SecretRef: "my-addon", SecretNamespace: "other-namespace"},
			wantNotFound: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cluster := newTestCluster(func(c *v1beta1.Cluster) {
				c.Spec.Addons = []v1beta1.Addon{tt.addon}
			})
			s := New(cluster, fake.NewClientBuilder().WithObjects(tt.objs...).Build(), "", "", "", nil)

			volumes, mounts, err := s.buildAddonsVolumes(t.Context())
			if tt.wantNotFound {
				assert.True(t, apierrors.IsNotFound(err))
				return
			}

			require.NoError(t, err)
			require.Len(t, volumes, 1)
			require.Len(t, mounts, 1)
			assert.Equal(t, "my-addon", volumes[0].Secret.SecretName)
		})
	}
}
