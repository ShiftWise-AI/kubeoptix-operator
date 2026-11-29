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

	lock := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name:      constants.InstallationLock,
		Namespace: constants.DefaultNamespace,
	}}
	if err := controllerutil.SetControllerReference(instance, lock, r.Scheme); err != nil {
		return "", fmt.Errorf("set installation lock owner: %w", err)
	}
	if err := r.Create(ctx, lock); err == nil {
		return "", nil
	} else if !apierrors.IsAlreadyExists(err) {
		return "", fmt.Errorf("create installation lock: %w", err)
	}
	if err := r.reader().Get(ctx, client.ObjectKeyFromObject(lock), lock); err != nil {
		return "", fmt.Errorf("read installation lock: %w", err)
	}
	owner := metav1.GetControllerOf(lock)
	if owner == nil || owner.Kind != "ShiftWise" || owner.APIVersion != shiftwisev1alpha1.GroupVersion.String() {
		return fmt.Sprintf("ConfigMap %s/%s is not a ShiftWise installation lock", lock.Namespace, lock.Name), nil
	}
	if owner.UID != instance.UID || !lock.DeletionTimestamp.IsZero() {
		return "another ShiftWise installation holds the installation lock", nil
	}
	return "", nil
}

func (r *ShiftWiseReconciler) releaseInstallation(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise) (bool, error) {
	lock := &corev1.ConfigMap{}
	key := client.ObjectKey{Namespace: constants.DefaultNamespace, Name: constants.InstallationLock}
	if err := r.reader().Get(ctx, key, lock); apierrors.IsNotFound(err) {
		return true, nil
	} else if err != nil {
		return false, fmt.Errorf("read installation lock during cleanup: %w", err)
	}
	owner := metav1.GetControllerOf(lock)
	if owner == nil || owner.UID != instance.UID {
		return true, nil
	}
	if lock.DeletionTimestamp.IsZero() {
		uid := lock.UID
		if err := r.Delete(ctx, lock, &client.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			return false, fmt.Errorf("delete installation lock: %w", err)
		}
	}
	return false, nil
}
