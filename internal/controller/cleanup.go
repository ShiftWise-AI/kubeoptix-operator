package controller

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/operands"
)

func (r *ShiftWiseReconciler) reader() client.Reader {
	if r.APIReader != nil {
		return r.APIReader
	}
	return r.Client
}

func managedByInstance(obj client.Object, instance *shiftwisev1alpha1.ShiftWise) (bool, bool) {
	if controller := metav1.GetControllerOf(obj); controller != nil && controller.UID != instance.UID {
		return false, false
	}
	if uid := obj.GetAnnotations()[constants.OwnerUIDAnnotation]; uid != "" {
		return uid == string(instance.UID), false
	}
	for _, owner := range obj.GetOwnerReferences() {
		if owner.UID == instance.UID && instance.UID != "" {
			return true, false
		}
	}
	labels := obj.GetLabels()
	legacy := labels["app.kubernetes.io/managed-by"] == constants.ManagedBy &&
		labels["app.kubernetes.io/part-of"] == constants.AppName
	return legacy, legacy
}

func (r *ShiftWiseReconciler) deleteManaged(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, obj client.Object, allowLegacy bool) (bool, error) {
	err := r.reader().Get(ctx, client.ObjectKeyFromObject(obj), obj)
	if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %T %s: %w", obj, client.ObjectKeyFromObject(obj), err)
	}
	owned, legacy := managedByInstance(obj, instance)
	if !owned {
		logf.FromContext(ctx).Info("preserving resource not owned by this installation", "resource", fmt.Sprintf("%T", obj), "name", client.ObjectKeyFromObject(obj))
		return false, nil
	}
	if legacy && !allowLegacy {
		return false, fmt.Errorf("cannot safely remove legacy %T %s while multiple ShiftWise instances exist", obj, client.ObjectKeyFromObject(obj))
	}
	if obj.GetDeletionTimestamp().IsZero() {
		uid := obj.GetUID()
		propagation := metav1.DeletePropagationForeground
		if err := r.Delete(ctx, obj, &client.DeleteOptions{
			Preconditions:     &metav1.Preconditions{UID: &uid},
			PropagationPolicy: &propagation,
		}); err != nil && !apierrors.IsNotFound(err) {
			return false, fmt.Errorf("delete %T %s: %w", obj, client.ObjectKeyFromObject(obj), err)
		}
	}
	logf.FromContext(ctx).Info("waiting for resource deletion", "resource", fmt.Sprintf("%T", obj), "name", client.ObjectKeyFromObject(obj), "finalizers", obj.GetFinalizers())
	return true, nil
}

func (r *ShiftWiseReconciler) cleanup(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, s operands.Settings) (bool, error) {
	instances := &shiftwisev1alpha1.ShiftWiseList{}
	if err := r.reader().List(ctx, instances); err != nil {
		return false, fmt.Errorf("list ShiftWise instances before cleanup: %w", err)
	}
	allowLegacy := len(instances.Items) <= 1

	if err := r.markIndirectResources(ctx, instance, s, allowLegacy); err != nil {
		return false, err
	}

	workloads := []client.Object{}
	for _, name := range []string{constants.HarvesterName, constants.AnalyzerName, constants.CoreAIName, constants.ConfigurationsName, constants.ReporterName, constants.DashboardName, constants.PostgresName} {
		workloads = append(workloads, &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace}})
	}
	pending, err := r.deleteObjects(ctx, instance, workloads, allowLegacy)
	if err != nil || pending {
		return false, err
	}

	objects := operands.ClusterScopedFor(s)
	for _, name := range []string{constants.HarvesterAPIService, constants.AnalyzerAPIService, constants.CoreAIAPIService, constants.ConfigurationsAPIService, constants.ReporterAPIService, constants.DashboardService, constants.PostgresName} {
		objects = append(objects, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace}})
	}
	for _, name := range []string{constants.SharedServiceAccount, constants.HarvesterServiceAccount, constants.ConfigurationsName, constants.DashboardServiceAccount, constants.PostgresName} {
		objects = append(objects, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace}})
	}
	for _, name := range []string{constants.PostgresSecretName, constants.DashboardOAuthSecret, constants.DashboardTLSSecret} {
		objects = append(objects, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.Namespace}})
	}
	objects = append(objects,
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole, Namespace: s.Namespace}},
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole, Namespace: s.Namespace}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardConfigMap, Namespace: s.Namespace}},
		&policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: constants.ConfigurationsName, Namespace: s.Namespace}},
		&policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: constants.ReporterName, Namespace: s.Namespace}},
	)
	route := &unstructured.Unstructured{}
	route.SetGroupVersionKind(schema.GroupVersionKind{Group: "route.openshift.io", Version: "v1", Kind: "Route"})
	route.SetName(constants.DashboardRoute)
	route.SetNamespace(s.Namespace)
	objects = append(objects, route)
	pending, err = r.deleteObjects(ctx, instance, objects, allowLegacy)
	if err != nil || pending {
		return false, err
	}

	claims := &corev1.PersistentVolumeClaimList{}
	if err := r.reader().List(ctx, claims, client.InNamespace(s.Namespace)); err != nil {
		return false, fmt.Errorf("list PVCs in %s: %w", s.Namespace, err)
	}
	var pvcs []client.Object
	for i := range claims.Items {
		pvc := &claims.Items[i]
		if instance.Spec.Storage.ExistingClaim != "" && pvc.Name == instance.Spec.Storage.ExistingClaim {
			continue
		}
		if pvc.Name == s.ClaimName || isPostgresClaim(pvc) {
			pvcs = append(pvcs, pvc)
		}
	}
	pending, err = r.deleteObjects(ctx, instance, pvcs, allowLegacy)
	if err != nil || pending {
		return false, err
	}

	operatorNamespace, err := operatorNamespace()
	if err != nil {
		return false, err
	}
	if !allowLegacy || operatorNamespace == "" || s.Namespace == instance.Namespace || s.Namespace == operatorNamespace || instance.Spec.Storage.ExistingClaim != "" {
		logf.FromContext(ctx).Info("preserving application namespace", "namespace", s.Namespace)
		return true, nil
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: s.Namespace}}
	pending, err = r.deleteObjects(ctx, instance, []client.Object{ns}, allowLegacy)
	return !pending && err == nil, err
}

func operatorNamespace() (string, error) {
	if ns := strings.TrimSpace(os.Getenv("POD_NAMESPACE")); ns != "" {
		return ns, nil
	}
	data, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace")
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read operator namespace: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

func (r *ShiftWiseReconciler) deleteObjects(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, objects []client.Object, allowLegacy bool) (bool, error) {
	pending := false
	for _, obj := range objects {
		wait, err := r.deleteManaged(ctx, instance, obj, allowLegacy)
		if err != nil {
			return pending, err
		}
		pending = pending || wait
	}
	return pending, nil
}

func isPostgresClaim(pvc *corev1.PersistentVolumeClaim) bool {
	prefix := "data-" + constants.PostgresName + "-"
	if !strings.HasPrefix(pvc.Name, prefix) {
		return false
	}
	if _, err := strconv.ParseUint(strings.TrimPrefix(pvc.Name, prefix), 10, 32); err != nil {
		return false
	}
	return pvc.Labels["app.kubernetes.io/name"] == constants.PostgresName &&
		pvc.Labels["app.kubernetes.io/instance"] == constants.PostgresName
}

func (r *ShiftWiseReconciler) markIndirectResources(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, s operands.Settings, allowLegacy bool) error {
	sts := &appsv1.StatefulSet{}
	err := r.reader().Get(ctx, client.ObjectKey{Name: constants.PostgresName, Namespace: s.Namespace}, sts)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("read PostgreSQL StatefulSet: %w", err)
	}
	markClaims := false
	var postgresUID string
	if err == nil {
		owned, legacy := managedByInstance(sts, instance)
		markClaims = owned && (!legacy || allowLegacy)
		postgresUID = string(sts.UID)
	} else {
		// Old StatefulSet PVCs had only the template's name and selector labels.
		// Adopt them only when there is no other ShiftWise instance.
		markClaims = allowLegacy
	}
	if markClaims {
		claims := &corev1.PersistentVolumeClaimList{}
		if err := r.reader().List(ctx, claims, client.InNamespace(s.Namespace)); err != nil {
			return fmt.Errorf("list PostgreSQL PVCs: %w", err)
		}
		for i := range claims.Items {
			pvc := &claims.Items[i]
			if isPostgresClaim(pvc) && pvc.Name != instance.Spec.Storage.ExistingClaim {
				if err := r.markIndirect(ctx, instance, pvc, postgresUID); err != nil {
					return err
				}
			}
		}
	}
	service := &corev1.Service{}
	err = r.reader().Get(ctx, client.ObjectKey{Name: constants.DashboardService, Namespace: s.Namespace}, service)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("read dashboard service: %w", err)
	}
	if err == nil {
		owned, legacy := managedByInstance(service, instance)
		if owned && (!legacy || allowLegacy) {
			secret := &corev1.Secret{}
			err = r.reader().Get(ctx, client.ObjectKey{Name: constants.DashboardTLSSecret, Namespace: s.Namespace}, secret)
			if err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("read dashboard TLS secret: %w", err)
			}
			if err == nil && service.UID != "" && secret.Annotations["service.beta.openshift.io/originating-service-uid"] == string(service.UID) {
				return r.markIndirect(ctx, instance, secret, string(service.UID))
			}
		}
	}
	return nil
}

func (r *ShiftWiseReconciler) markIndirect(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, obj client.Object, parentUID string) error {
	if owner := obj.GetAnnotations()[constants.OwnerUIDAnnotation]; owner != "" && owner != string(instance.UID) {
		return fmt.Errorf("%T %s belongs to another installation", obj, client.ObjectKeyFromObject(obj))
	}
	if controller := metav1.GetControllerOf(obj); controller != nil {
		return nil
	}
	for _, owner := range obj.GetOwnerReferences() {
		if string(owner.UID) != parentUID && owner.UID != instance.UID {
			return fmt.Errorf("%T %s has an unrelated owner", obj, client.ObjectKeyFromObject(obj))
		}
	}
	before := obj.DeepCopyObject().(client.Object)
	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	if annotations[constants.OwnerUIDAnnotation] == string(instance.UID) {
		return nil
	}
	annotations[constants.OwnerUIDAnnotation] = string(instance.UID)
	obj.SetAnnotations(annotations)
	if err := r.Patch(ctx, obj, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("mark %T %s for cleanup: %w", obj, client.ObjectKeyFromObject(obj), err)
	}
	return nil
}
