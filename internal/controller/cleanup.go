package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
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
	objects = append(objects,
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole, Namespace: s.Namespace}},
		&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole, Namespace: s.Namespace}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardConfigMap, Namespace: s.Namespace}},
		&policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: constants.ConfigurationsName, Namespace: s.Namespace}},
		&policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: constants.ReporterName, Namespace: s.Namespace}},
	)
	for _, policy := range operands.NetworkPolicyNames(s) {
		objects = append(objects, &networkingv1.NetworkPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: policy, Namespace: s.Namespace},
		})
	}
	route := &unstructured.Unstructured{}
	route.SetGroupVersionKind(schema.GroupVersionKind{Group: "route.openshift.io", Version: "v1", Kind: "Route"})
	route.SetName(constants.DashboardRoute)
	route.SetNamespace(s.Namespace)
	objects = append(objects, route)
	pending, err = r.deleteObjects(ctx, instance, objects, allowLegacy)
	if err != nil || pending {
		return false, err
	}

	logf.FromContext(ctx).Info("preserving application data and secrets", "namespace", s.Namespace)
	return true, nil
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
