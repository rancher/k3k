package cluster

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
)

func (c *Reconciler) token(ctx context.Context, cluster *v1beta1.Cluster) (string, error) {
	if cluster.Spec.TokenSecretRef == nil {
		return c.ensureTokenSecret(ctx, cluster)
	}
	// the token Secret is always read from the Cluster namespace
	nn := types.NamespacedName{
		Name:      cluster.Spec.TokenSecretRef.Name,
		Namespace: cluster.Namespace,
	}

	var tokenSecret corev1.Secret

	if err := c.Client.Get(ctx, nn, &tokenSecret); err != nil {
		return "", err
	}

	if _, ok := tokenSecret.Data["token"]; !ok {
		return "", fmt.Errorf("no token field in secret %s/%s", nn.Namespace, nn.Name)
	}

	return string(tokenSecret.Data["token"]), nil
}

func (c *Reconciler) ensureTokenSecret(ctx context.Context, cluster *v1beta1.Cluster) (string, error) {
	log := ctrl.LoggerFrom(ctx)

	// check if the secret is already created
	key := types.NamespacedName{
		Name:      TokenSecretName(cluster.Name),
		Namespace: cluster.Namespace,
	}

	var tokenSecret corev1.Secret
	if err := c.Client.Get(ctx, key, &tokenSecret); err != nil {
		if !apierrors.IsNotFound(err) {
			return "", err
		}
	}

	if tokenSecret.Data != nil {
		return string(tokenSecret.Data["token"]), nil
	}

	log.V(1).Info("Token secret is not specified, creating a random token")

	token, err := random(16)
	if err != nil {
		return "", err
	}

	tokenSecret = TokenSecretObj(token, cluster.Name, cluster.Namespace)
	key = client.ObjectKeyFromObject(&tokenSecret)

	result, err := controllerutil.CreateOrUpdate(ctx, c.Client, &tokenSecret, func() error {
		return controllerutil.SetControllerReference(cluster, &tokenSecret, c.Client.Scheme())
	})

	if result != controllerutil.OperationResultNone {
		log.V(1).Info("Ensuring tokenSecret", "key", key, "result", result)
	}

	return token, err
}

func random(size int) (string, error) {
	token := make([]byte, size)

	_, err := rand.Read(token)
	if err != nil {
		return "", err
	}

	return hex.EncodeToString(token), err
}

// TokenSecretObj returns the Secret holding a cluster's server token.
func TokenSecretObj(token, name, namespace string) corev1.Secret {
	return corev1.Secret{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "v1",
			Kind:       "Secret",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      TokenSecretName(name),
			Namespace: namespace,
		},
		Data: map[string][]byte{
			"token": []byte(token),
		},
	}
}

// TokenSecretName returns the name of the secret that holds the token of the given cluster.
func TokenSecretName(clusterName string) string {
	return controller.SafeConcatNameWithPrefix(clusterName, "token")
}

// GetClusterToken returns the token of the given cluster, reading it from the
// referenced token secret if one is set, or from the generated token secret otherwise.
func GetClusterToken(ctx context.Context, client client.Client, cluster *v1beta1.Cluster) (string, error) {
	tokenSecretName := TokenSecretName(cluster.Name)
	if cluster.Spec.TokenSecretRef != nil && cluster.Spec.TokenSecretRef.Name != "" {
		tokenSecretName = cluster.Spec.TokenSecretRef.Name
	}

	var tokenSecret corev1.Secret
	if err := client.Get(ctx, types.NamespacedName{Name: tokenSecretName, Namespace: cluster.Namespace}, &tokenSecret); err != nil {
		return "", err
	}

	if tokenSecret.Data != nil {
		return string(tokenSecret.Data["token"]), nil
	}

	return "", errors.New("token secret is empty")
}
