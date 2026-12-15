package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/operands"
)

const (
	lockOwnerNamespace = "shiftwise.ai/owner-namespace"
	lockOwnerName      = "shiftwise.ai/owner-name"
)

func (r *ShiftWiseReconciler) claimInstallation(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise) (string, error) {
	instances := &shiftwisev1alpha1.ShiftWiseList{}
	if err := r.reader().List(ctx, instances); err != nil {
		return "", fmt.Errorf("list ShiftWise instances before installation: %w", err)
	}
	for i := range instances.Items {
		other := &instances.Items[i]
		if other.UID != instance.UID && controllerutil.ContainsFinalizer(other, constants.Finalizer) {
			return fmt.Sprintf("another ShiftWise installation exists: %s/%s", other.Namespace, other.Name), nil
		}
	}

	if err := operands.ReconcileNamespace(operands.WithInstallation(ctx, instance.UID), r.Client, operands.FromCR(instance)); err != nil {
		return "", fmt.Errorf("create installation namespace: %w", err)
	}
	lock := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name:      constants.InstallationLock,
		Namespace: constants.DefaultNamespace,
		Annotations: map[string]string{
			constants.OwnerUIDAnnotation: string(instance.UID),
			lockOwnerNamespace:           instance.Namespace,
			lockOwnerName:                instance.Name,
		},
	}}
	if instance.Namespace == lock.Namespace {
		if err := controllerutil.SetControllerReference(instance, lock, r.Scheme); err != nil {
			return "", fmt.Errorf("set installation lock owner: %w", err)
		}
	}
	if err := r.Create(ctx, lock); err == nil {
		return "", nil
	} else if !apierrors.IsAlreadyExists(err) {
		return "", fmt.Errorf("create installation lock: %w", err)
	}
	existing := &corev1.ConfigMap{}
	if err := r.reader().Get(ctx, client.ObjectKeyFromObject(lock), existing); err != nil {
		return "", fmt.Errorf("read installation lock: %w", err)
	}
	lock = existing
	ownerUID, ownerNamespace, ownerName := installationLockOwner(lock)
	if ownerUID == "" {
		return fmt.Sprintf("ConfigMap %s/%s is not a ShiftWise installation lock", lock.Namespace, lock.Name), nil
	}
	if ownerUID != string(instance.UID) {
		if ownerNamespace != "" && ownerName != "" {
			owner := &shiftwisev1alpha1.ShiftWise{}
			err := r.reader().Get(ctx, client.ObjectKey{Namespace: ownerNamespace, Name: ownerName}, owner)
			if apierrors.IsNotFound(err) || (err == nil && string(owner.UID) != ownerUID) {
				uid := lock.UID
				version := lock.ResourceVersion
				if err := r.Delete(ctx, lock, &client.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &version}}); err != nil && !apierrors.IsNotFound(err) {
					return "", fmt.Errorf("remove stale installation lock: %w", err)
				}
				return "waiting for stale installation lock removal", nil
			}
			if err != nil {
				return "", fmt.Errorf("read installation lock owner: %w", err)
			}
		}
		return "another ShiftWise installation holds the installation lock", nil
	}
	if !lock.DeletionTimestamp.IsZero() {
		return "another ShiftWise installation holds the installation lock", nil
	}
	return "", nil
}

func installationLockOwner(lock *corev1.ConfigMap) (string, string, string) {
	if owner := metav1.GetControllerOf(lock); owner != nil {
		if owner.Kind == "ShiftWise" && owner.APIVersion == shiftwisev1alpha1.GroupVersion.String() {
			return string(owner.UID), lock.Namespace, owner.Name
		}
		return "", "", ""
	}
	annotations := lock.GetAnnotations()
	if annotations[lockOwnerNamespace] == "" || annotations[lockOwnerName] == "" {
		return "", "", ""
	}
	return annotations[constants.OwnerUIDAnnotation], annotations[lockOwnerNamespace], annotations[lockOwnerName]
}

func (r *ShiftWiseReconciler) releaseInstallation(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise) (bool, error) {
	lock := &corev1.ConfigMap{}
	key := client.ObjectKey{Namespace: constants.DefaultNamespace, Name: constants.InstallationLock}
	if err := r.reader().Get(ctx, key, lock); apierrors.IsNotFound(err) {
		return true, nil
	} else if err != nil {
		return false, fmt.Errorf("read installation lock during cleanup: %w", err)
	}
	ownerUID, ownerNamespace, ownerName := installationLockOwner(lock)
	if ownerUID != string(instance.UID) || ownerNamespace != instance.Namespace || ownerName != instance.Name {
		return true, nil
	}
	if lock.DeletionTimestamp.IsZero() {
		uid := lock.UID
		version := lock.ResourceVersion
		if err := r.Delete(ctx, lock, &client.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &version}}); err != nil && !apierrors.IsNotFound(err) {
			return false, fmt.Errorf("delete installation lock: %w", err)
		}
	}
	return false, nil
}
