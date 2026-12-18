package translate

import (
	"testing"

	"github.com/stretchr/testify/assert"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestIsSyncedFrom(t *testing.T) {
	translator := newTranslator("my-cluster", "my-namespace")
	virtual := virtualSecret("web", "default")

	t.Run("a copy made by TranslateTo", func(t *testing.T) {
		assert.True(t, translator.IsSyncedFrom(translatedCopy(translator, virtual), virtual))
	})

	t.Run("an object without the markers", func(t *testing.T) {
		unrelated := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "web-default-my-cluster", Namespace: "my-namespace"}}

		assert.False(t, translator.IsSyncedFrom(unrelated, virtual))
	})

	t.Run("a copy of another virtual object", func(t *testing.T) {
		other := virtualSecret("db", "default")

		assert.False(t, translator.IsSyncedFrom(translatedCopy(translator, other), virtual))
	})

	t.Run("a copy of an object with the same name in another namespace", func(t *testing.T) {
		other := virtualSecret("web", "staging")

		assert.False(t, translator.IsSyncedFrom(translatedCopy(translator, other), virtual))
	})

	t.Run("a copy made for another virtual cluster", func(t *testing.T) {
		other := newTranslator("other-cluster", "my-namespace")

		assert.False(t, translator.IsSyncedFrom(translatedCopy(other, virtual), virtual))
	})
}

func virtualSecret(name, namespace string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}
}

func translatedCopy(translator *ToHostTranslator, virtual *corev1.Secret) *corev1.Secret {
	host := virtual.DeepCopy()
	translator.TranslateTo(host)

	return host
}
