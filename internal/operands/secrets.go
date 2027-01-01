package operands

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func reconcileRuntimeSecret(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	secret := &corev1.Secret{
		ObjectMeta: objectMeta(constants.RuntimeSecretName, s.Namespace, labels(constants.ConfigurationsName, constants.ConfigurationsName)),
		Type:       corev1.SecretTypeOpaque,
	}
	return reconcilePersistentGeneratedSecret(ctx, c, scheme, owner, secret, constants.RuntimeTokenKey, rand.Reader)
}

func ReconcileConfigurationsStorageSecret(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	secret := &corev1.Secret{
		ObjectMeta: objectMeta(constants.StorageSecretName, s.Namespace, labels(constants.ConfigurationsName, constants.ConfigurationsName)),
		Type:       corev1.SecretTypeOpaque,
	}
	key := client.ObjectKeyFromObject(secret)
	existing := &corev1.Secret{}
	err := c.Get(ctx, key, existing)
	switch {
	case err == nil:
		if err := validateStorageSecret(key, existing); err != nil {
			return err
		}
		return releasePersistentSecretOwner(ctx, c, existing, owner)
	case !apierrors.IsNotFound(err):
		return fmt.Errorf("get secret %s: %w", key, err)
	}

	safe, err := storageKeyCreationSafe(ctx, c, s)
	if err != nil {
		return err
	}
	if !safe {
		return fmt.Errorf("refusing to create secret %s for existing file-backed data; restore the original Secret from backup", key)
	}

	value, err := randomBase64(32, rand.Reader)
	if err != nil {
		return fmt.Errorf("generate storage key for secret %s: %w", key, err)
	}
	secret.StringData = map[string]string{constants.StorageKey: value}
	if err := applyIfMissing(ctx, c, scheme, nil, secret); err != nil {
		return err
	}
	if err := c.Get(ctx, key, existing); err != nil {
		return fmt.Errorf("read generated storage secret %s: %w", key, err)
	}
	if err := validateStorageSecret(key, existing); err != nil {
		return err
	}
	return releasePersistentSecretOwner(ctx, c, existing, owner)
}

func storageKeyCreationSafe(ctx context.Context, c client.Client, s Settings) (bool, error) {
	claim := &corev1.PersistentVolumeClaim{}
	err := c.Get(ctx, client.ObjectKey{Name: s.ClaimName, Namespace: s.Namespace}, claim)
	if apierrors.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read shared PVC before creating storage key: %w", err)
	}

	configurations := &appsv1.StatefulSet{}
	err = c.Get(ctx, client.ObjectKey{Name: constants.ConfigurationsName, Namespace: s.Namespace}, configurations)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read Configurations workload before creating storage key: %w", err)
	}
	if len(configurations.Spec.Template.Spec.Containers) == 0 {
		return false, nil
	}
	for _, source := range configurations.Spec.Template.Spec.Containers[0].EnvFrom {
		if source.SecretRef != nil && source.SecretRef.Name == s.PostgresSecret {
			return true, nil
		}
	}
	return false, nil
}

// reconcileGeneratedSecret preserves existing credentials and only uses randomness
// when a Secret needs to be created. The source must be crypto/rand.Reader in production.
func reconcileGeneratedSecret(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, secret *corev1.Secret, field string, source io.Reader) error {
	key := client.ObjectKeyFromObject(secret)
	if err := c.Get(ctx, key, &corev1.Secret{}); err == nil {
		return nil
	} else if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get secret %s: %w", key, err)
	}
	value, err := randomAlphanum(24, source)
	if err != nil {
		return fmt.Errorf("generate credential for secret %s: %w", key, err)
	}
	if secret.StringData == nil {
		secret.StringData = make(map[string]string)
	}
	secret.StringData[field] = value
	return applyIfMissing(ctx, c, scheme, owner, secret)
}

func reconcilePersistentGeneratedSecret(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, secret *corev1.Secret, field string, source io.Reader) error {
	if err := reconcileGeneratedSecret(ctx, c, scheme, nil, secret, field, source); err != nil {
		return err
	}
	existing := &corev1.Secret{}
	if err := c.Get(ctx, client.ObjectKeyFromObject(secret), existing); err != nil {
		return fmt.Errorf("read persistent secret %s: %w", client.ObjectKeyFromObject(secret), err)
	}
	return releasePersistentSecretOwner(ctx, c, existing, owner)
}

func releasePersistentSecretOwner(ctx context.Context, c client.Client, secret *corev1.Secret, owner client.Object) error {
	if owner == nil || owner.GetUID() == "" {
		return nil
	}
	refs := secret.GetOwnerReferences()
	filtered := make([]metav1.OwnerReference, 0, len(refs))
	for _, ref := range refs {
		if ref.UID != owner.GetUID() {
			filtered = append(filtered, ref)
		}
	}
	if len(filtered) == len(refs) {
		return nil
	}
	before := secret.DeepCopy()
	secret.SetOwnerReferences(filtered)
	if err := c.Patch(ctx, secret, client.MergeFrom(before)); err != nil {
		return fmt.Errorf("remove installation owner from persistent secret %s: %w", client.ObjectKeyFromObject(secret), err)
	}
	return nil
}

func randomAlphanum(n int, source io.Reader) (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	// ReadFull propagates reader errors and never returns a partially generated secret.
	if _, err := io.ReadFull(source, b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

func randomBase64(n int, source io.Reader) (string, error) {
	value := make([]byte, n)
	if _, err := io.ReadFull(source, value); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(value), nil
}

func validateStorageSecret(key client.ObjectKey, secret *corev1.Secret) error {
	value, ok := secret.Data[constants.StorageKey]
	if !ok {
		value = []byte(secret.StringData[constants.StorageKey])
		ok = len(value) != 0
	}
	if !ok {
		return fmt.Errorf("secret %s is missing required key %q; restore the original Secret or recover it from backup", key, constants.StorageKey)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(value)))
	if err != nil || len(decoded) != 32 {
		return fmt.Errorf("secret %s key %q is invalid; restore the original Secret or recover it from backup", key, constants.StorageKey)
	}
	return nil
}
