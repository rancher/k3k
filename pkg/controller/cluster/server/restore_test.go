package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	corev1 "k8s.io/api/core/v1"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func TestRestoreJobsUseServerImagePullSecrets(t *testing.T) {
	cluster := newTestCluster(func(c *v1beta1.Cluster) {
		c.Spec.Version = "v1.37.2-k3s1"
	})
	s := New(cluster, nil, "", "registry.example.test/k3s", "", []string{"registry-credentials"})
	restore := &v1beta1.EtcdRestore{Name: "test-restore", Namespace: cluster.Namespace}
	snapshot := &v1beta1.EtcdSnapshot{Status: v1beta1.EtcdSnapshotStatus{Filename: "test-snapshot"}}

	jobs, err := s.RestoreJobs(t.Context(), restore, snapshot, 3)
	require.NoError(t, err)
	require.Len(t, jobs.Items, 3)

	want := []corev1.LocalObjectReference{{Name: "registry-credentials"}}
	for _, job := range jobs.Items {
		assert.Equal(t, want, job.Spec.Template.Spec.ImagePullSecrets, "pull secrets for Job %s", job.Name)
	}
}

func Test_baseRestorePodSpec_PriorityClassName(t *testing.T) {
	tests := map[string]struct {
		spec   string
		policy *v1beta1.AppliedPolicy
		want   string
	}{
		"priority class from the spec": {
			spec: "from-spec",
			want: "from-spec",
		},
		"priority class from the policy takes precedence": {
			spec:   "from-spec",
			policy: &v1beta1.AppliedPolicy{PriorityClass: new("from-policy")},
			want:   "from-policy",
		},
		"policy with an empty priority class falls back to the spec": {
			spec:   "from-spec",
			policy: &v1beta1.AppliedPolicy{PriorityClass: new("")},
			want:   "from-spec",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cluster := newTestCluster(func(c *v1beta1.Cluster) {
				c.Spec.PriorityClass = tt.spec
				c.Status.Policy = tt.policy
			})

			s := &Server{cluster: cluster}
			podSpec := s.baseRestorePodSpec(context.Background(), "rancher/k3s:latest", "test", 0)

			assert.Equal(t, tt.want, podSpec.PriorityClassName)
		})
	}
}
