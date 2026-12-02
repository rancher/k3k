package controller

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
)

func Test_FilterDNSNames(t *testing.T) {
	tests := map[string]struct {
		names    []string
		expected []string
	}{
		"no names": {
			names:    nil,
			expected: nil,
		},
		"only IPs": {
			names:    []string{"10.0.0.5", "192.168.1.1", "::1"},
			expected: []string{},
		},
		"only DNS names": {
			names:    []string{"my-cluster.example.com", "other.example.com"},
			expected: []string{"my-cluster.example.com", "other.example.com"},
		},
		"mixed IPs and DNS names keeps the order": {
			names:    []string{"10.0.0.5", "my-cluster.example.com", "fd00::1", "other.example.com"},
			expected: []string{"my-cluster.example.com", "other.example.com"},
		},
		"wildcards are kept": {
			names:    []string{"*.example.com"},
			expected: []string{"*.example.com"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			original := slices.Clone(tt.names)

			filtered := FilterDNSNames(tt.names)
			assert.Equal(t, tt.expected, filtered)

			// the given slice should be left untouched
			assert.Equal(t, original, tt.names)
		})
	}
}

func Test_K3S_Image(t *testing.T) {
	type args struct {
		cluster  *v1beta1.Cluster
		k3sImage string
	}

	tests := []struct {
		name         string
		args         args
		expectedData string
	}{
		{
			name: "cluster with assigned version spec",
			args: args{
				k3sImage: "rancher/k3s",
				cluster: &v1beta1.Cluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "mycluster",
						Namespace: "ns-1",
					},
					Spec: v1beta1.ClusterSpec{
						Version: "v1.2.3",
					},
				},
			},
			expectedData: "rancher/k3s:v1.2.3",
		},
		{
			name: "cluster with empty version spec and assigned hostVersion status",
			args: args{
				k3sImage: "rancher/k3s",
				cluster: &v1beta1.Cluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "mycluster",
						Namespace: "ns-1",
					},
					Status: v1beta1.ClusterStatus{
						HostVersion: "v4.5.6",
					},
				},
			},
			expectedData: "rancher/k3s:v4.5.6-k3s1",
		},
		{
			name: "cluster with empty version spec and empty hostVersion status",
			args: args{
				k3sImage: "rancher/k3s",
				cluster: &v1beta1.Cluster{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "mycluster",
						Namespace: "ns-1",
					},
				},
			},
			expectedData: "rancher/k3s:latest",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fullImage := K3SImage(tt.args.cluster, tt.args.k3sImage)
			assert.Equal(t, tt.expectedData, fullImage)
		})
	}
}

func Test_ReleaseName(t *testing.T) {
	tests := map[string]struct {
		version  string
		expected string
	}{
		"GA":     {version: "v1.37.1-k3s1", expected: "v1.37.1+k3s1"},
		"rc":     {version: "v1.37.1-rc2-k3s1", expected: "v1.37.1-rc2+k3s1"},
		"latest": {version: "latest", expected: "latest"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.expected, K3sVersion{Raw: tt.version}.ReleaseName())
		})
	}
}

func Test_PriorityClassName(t *testing.T) {
	tests := map[string]struct {
		spec   string
		policy *v1beta1.AppliedPolicy
		want   string
	}{
		"no priority class": {},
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
		"policy without a priority class falls back to the spec": {
			spec:   "from-spec",
			policy: &v1beta1.AppliedPolicy{},
			want:   "from-spec",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cluster := &v1beta1.Cluster{
				Spec:   v1beta1.ClusterSpec{PriorityClass: tt.spec},
				Status: v1beta1.ClusterStatus{Policy: tt.policy},
			}

			assert.Equal(t, tt.want, PriorityClassName(cluster))
		})
	}
}

func Test_FilterResources(t *testing.T) {
	tests := map[string]struct {
		enabled       bool
		deleted       bool
		objLabels     map[string]string
		selector      map[string]string
		labelSelector *metav1.LabelSelector
		want          bool
	}{
		"disabled without deletion timestamp": {
			enabled: false,
			want:    false,
		},
		"disabled with deletion timestamp": {
			enabled: false,
			deleted: true,
			want:    true,
		},
		"enabled with no selectors matches everything": {
			enabled:   true,
			objLabels: map[string]string{"app": "web"},
			want:      true,
		},
		"enabled with empty label selector matches everything": {
			enabled:       true,
			objLabels:     map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{},
			want:          true,
		},
		"equality selector matches": {
			enabled:   true,
			objLabels: map[string]string{"app": "web"},
			selector:  map[string]string{"app": "web"},
			want:      true,
		},
		"equality selector does not match": {
			enabled:   true,
			objLabels: map[string]string{"app": "db"},
			selector:  map[string]string{"app": "web"},
			want:      false,
		},
		"matchLabels matches": {
			enabled:       true,
			objLabels:     map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			want:          true,
		},
		"matchLabels does not match": {
			enabled:       true,
			objLabels:     map[string]string{"app": "db"},
			labelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			want:          false,
		},
		"In matches": {
			enabled:   true,
			objLabels: map[string]string{"env": "prod"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpIn, Values: []string{"prod", "staging"}},
			}},
			want: true,
		},
		"In does not match": {
			enabled:   true,
			objLabels: map[string]string{"env": "dev"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpIn, Values: []string{"prod", "staging"}},
			}},
			want: false,
		},
		"NotIn matches": {
			enabled:   true,
			objLabels: map[string]string{"env": "dev"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpNotIn, Values: []string{"prod"}},
			}},
			want: true,
		},
		"NotIn does not match": {
			enabled:   true,
			objLabels: map[string]string{"env": "prod"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpNotIn, Values: []string{"prod"}},
			}},
			want: false,
		},
		"Exists matches": {
			enabled:   true,
			objLabels: map[string]string{"sync": "yes"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "sync", Operator: metav1.LabelSelectorOpExists},
			}},
			want: true,
		},
		"Exists does not match": {
			enabled:   true,
			objLabels: map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "sync", Operator: metav1.LabelSelectorOpExists},
			}},
			want: false,
		},
		"DoesNotExist matches": {
			enabled:   true,
			objLabels: map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "skip", Operator: metav1.LabelSelectorOpDoesNotExist},
			}},
			want: true,
		},
		"DoesNotExist does not match": {
			enabled:   true,
			objLabels: map[string]string{"skip": "true"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "skip", Operator: metav1.LabelSelectorOpDoesNotExist},
			}},
			want: false,
		},
		"selector and label selector both match": {
			enabled:   true,
			objLabels: map[string]string{"app": "web", "env": "prod"},
			selector:  map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpIn, Values: []string{"prod"}},
			}},
			want: true,
		},
		"selector matches but label selector does not": {
			enabled:   true,
			objLabels: map[string]string{"app": "web", "env": "dev"},
			selector:  map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpIn, Values: []string{"prod"}},
			}},
			want: false,
		},
		"label selector matches but selector does not": {
			enabled:   true,
			objLabels: map[string]string{"app": "db", "env": "prod"},
			selector:  map[string]string{"app": "web"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: metav1.LabelSelectorOpIn, Values: []string{"prod"}},
			}},
			want: false,
		},
		"invalid label selector without deletion timestamp": {
			enabled:   true,
			objLabels: map[string]string{"env": "prod"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: "Bogus", Values: []string{"prod"}},
			}},
			want: false,
		},
		"invalid label selector with deletion timestamp": {
			enabled:   true,
			deleted:   true,
			objLabels: map[string]string{"env": "prod"},
			labelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "env", Operator: "Bogus", Values: []string{"prod"}},
			}},
			want: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			obj := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "test",
					Labels: tt.objLabels,
				},
			}

			if tt.deleted {
				now := metav1.Now()
				obj.DeletionTimestamp = &now
			}

			got := FilterResources(t.Context(), obj, tt.enabled, tt.selector, tt.labelSelector)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_FilterResourcesWithFinalizer(t *testing.T) {
	const finalizer = "test.k3k.io/finalizer"

	selector := map[string]string{"app": "web"}

	tests := map[string]struct {
		enabled     bool
		terminating bool
		finalizer   bool
		objLabels   map[string]string
		want        bool
	}{
		"matching object": {
			enabled:   true,
			objLabels: map[string]string{"app": "web"},
			want:      true,
		},
		"not matching object": {
			enabled:   true,
			objLabels: map[string]string{"app": "db"},
			want:      false,
		},
		"terminating synced object that doesn't match": {
			enabled:     true,
			terminating: true,
			finalizer:   true,
			objLabels:   map[string]string{"app": "db"},
			want:        true,
		},
		"terminating synced object with sync disabled": {
			enabled:     false,
			terminating: true,
			finalizer:   true,
			want:        true,
		},
		"terminating object that was never synced and doesn't match": {
			enabled:     true,
			terminating: true,
			objLabels:   map[string]string{"app": "db"},
			want:        false,
		},
		"terminating object that was never synced and matches": {
			enabled:     true,
			terminating: true,
			objLabels:   map[string]string{"app": "web"},
			want:        false,
		},
		"terminating object that was never synced with sync disabled": {
			enabled:     false,
			terminating: true,
			want:        false,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "test", Labels: tt.objLabels}}

			if tt.terminating {
				now := metav1.Now()
				obj.DeletionTimestamp = &now
			}

			if tt.finalizer {
				obj.Finalizers = []string{finalizer}
			}

			got := FilterResourcesWithFinalizer(t.Context(), obj, finalizer, tt.enabled, selector, nil)
			assert.Equal(t, tt.want, got)
		})
	}
}
