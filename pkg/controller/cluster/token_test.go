package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func Test_token(t *testing.T) {
	tokenSecret := func(namespace string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "my-token", Namespace: namespace},
			Data:       map[string][]byte{"token": []byte(namespace + "-token")},
		}
	}

	tests := []struct {
		name         string
		objs         []client.Object
		ref          *corev1.SecretReference
		want         string
		wantNotFound bool
	}{
		{
			name: "reads the Secret from the cluster namespace",
			objs: []client.Object{tokenSecret("test-namespace"), tokenSecret("other-namespace")},
			ref:  &corev1.SecretReference{Name: "my-token"},
			want: "test-namespace-token",
		},
		{
			name: "ignores the namespace of the reference",
			objs: []client.Object{tokenSecret("test-namespace"), tokenSecret("other-namespace")},
			ref:  &corev1.SecretReference{Name: "my-token", Namespace: "other-namespace"},
			want: "test-namespace-token",
		},
		{
			name:         "does not read a Secret from another namespace",
			objs:         []client.Object{tokenSecret("other-namespace")},
			ref:          &corev1.SecretReference{Name: "my-token", Namespace: "other-namespace"},
			wantNotFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &ClusterReconciler{Client: newTestClient(t, tt.objs...)}

			cluster := &v1beta1.Cluster{
				ObjectMeta: metav1.ObjectMeta{Name: "test-cluster", Namespace: "test-namespace"},
				Spec:       v1beta1.ClusterSpec{TokenSecretRef: tt.ref},
			}

			got, err := r.token(t.Context(), cluster)
			if tt.wantNotFound {
				assert.True(t, apierrors.IsNotFound(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
