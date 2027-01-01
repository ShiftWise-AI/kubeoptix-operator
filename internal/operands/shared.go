package operands

import (
	"context"
	"fmt"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

func ReconcileNamespace(ctx context.Context, c client.Client, s Settings) error {
	existing := &corev1.Namespace{}
	err := c.Get(ctx, client.ObjectKey{Name: s.Namespace}, existing)
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name: s.Namespace,
		Labels: map[string]string{
			"app.kubernetes.io/managed-by": constants.ManagedBy,
			"app.kubernetes.io/part-of":    constants.AppName,
			"app.kubernetes.io/name":       constants.AppName,
		},
	}}
	markInstallation(ctx, ns)
	if err := c.Create(ctx, ns); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

func reconcileSharedPVC(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	existing := &corev1.PersistentVolumeClaim{}
	err := c.Get(ctx, client.ObjectKey{Name: s.ClaimName, Namespace: s.Namespace}, existing)
	if err == nil || !apierrors.IsNotFound(err) {
		return err
	}
	size, err := resource.ParseQuantity(s.StorageSize)
	if err != nil {
		return fmt.Errorf("invalid spec.storage.size %q: %w", s.StorageSize, err)
	}
	if size.Sign() <= 0 {
		return fmt.Errorf("invalid spec.storage.size %q: must be greater than zero", s.StorageSize)
	}
	modes := accessModes(s.AccessModes)
	storageClass := s.StorageClass
	if len(modes) == 0 {
		class, err := selectedStorageClass(ctx, c, storageClass)
		if err != nil {
			return err
		}
		storageClass = class.Name
		support, annotated := class.Annotations["shiftwise.ai/rwx-supported"]
		switch {
		case support == "true":
			modes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany}
		case support == "false":
			modes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
			logf.FromContext(ctx).Info("using ReadWriteOnce for shared storage; all consumers must run on the same node", "storageClass", class.Name)
		case !annotated && class.Name == "crc-csi-hostpath-provisioner" && class.Provisioner == "kubevirt.io.hostpath-provisioner":
			logf.FromContext(ctx).Info("using ReadWriteMany for CRC hostpath storage", "storageClass", class.Name)
			modes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany}
		default:
			return fmt.Errorf("StorageClass %q does not declare RWX support; set spec.storage.accessModes explicitly or annotate the StorageClass shiftwise.ai/rwx-supported=true or false", class.Name)
		}
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: objectMeta(s.ClaimName, s.Namespace, labels("data", s.Instance)),
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: modes,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: size,
				},
			},
		},
	}
	if storageClass != "" {
		pvc.Spec.StorageClassName = &storageClass
	}
	return applyIfMissing(ctx, c, scheme, owner, pvc)
}

func selectedStorageClass(ctx context.Context, c client.Client, name string) (*storagev1.StorageClass, error) {
	if name != "" {
		class := &storagev1.StorageClass{}
		if err := c.Get(ctx, client.ObjectKey{Name: name}, class); err != nil {
			return nil, fmt.Errorf("read StorageClass %q: %w", name, err)
		}
		return class, nil
	}
	classes := &storagev1.StorageClassList{}
	if err := c.List(ctx, classes); err != nil {
		return nil, fmt.Errorf("list default StorageClasses: %w", err)
	}
	var selected *storagev1.StorageClass
	for i := range classes.Items {
		class := &classes.Items[i]
		if class.Annotations["storageclass.kubernetes.io/is-default-class"] != "true" &&
			class.Annotations["storageclass.beta.kubernetes.io/is-default-class"] != "true" {
			continue
		}
		if selected == nil || class.CreationTimestamp.After(selected.CreationTimestamp.Time) ||
			(class.CreationTimestamp.Equal(&selected.CreationTimestamp) && class.Name < selected.Name) {
			selected = class
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("no default StorageClass; set spec.storage.storageClassName and spec.storage.accessModes")
	}
	return selected, nil
}

func reconcileSharedServiceAccount(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	sa := &corev1.ServiceAccount{
		ObjectMeta: objectMeta(constants.SharedServiceAccount, s.Namespace, labels(constants.HarvesterName, s.Instance)),
	}
	return applyIfMissing(ctx, c, scheme, owner, sa)
}

func reconcileHarvesterServiceAccount(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, s Settings) error {
	sa := &corev1.ServiceAccount{
		ObjectMeta: objectMeta(constants.HarvesterServiceAccount, s.Namespace, labels(constants.HarvesterName, s.Instance)),
	}
	return applyIfMissing(ctx, c, scheme, owner, sa)
}

func reconcileClusterReaderBinding(ctx context.Context, c client.Client, scheme *runtime.Scheme, name, serviceAccount string, s Settings, ls map[string]string) error {
	crb := &rbacv1.ClusterRoleBinding{
		ObjectMeta: clusterMeta(name, ls),
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "ClusterRole",
			Name:     constants.ClusterReaderRole,
		},
		Subjects: []rbacv1.Subject{{
			Kind:      "ServiceAccount",
			Name:      serviceAccount,
			Namespace: s.Namespace,
		}},
	}
	return apply(ctx, c, scheme, nil, crb)
}

func ClusterScopedFor(s Settings) []client.Object {
	var objs []client.Object
	if s.Harvester {
		objs = append(objs,
			&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterName + "-cluster-reader"}},
			&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterInventoryRole}},
			&rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterInventoryRole}},
			&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole}},
			&rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterSecretsRole}},
			&admissionv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterName + "-max-replicas"}},
			&admissionv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.HarvesterName + "-max-replicas-binding"}},
		)
	}
	if s.Analyzer {
		objs = append(objs,
			&admissionv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: constants.AnalyzerName + "-max-replicas"}},
			&admissionv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.AnalyzerName + "-max-replicas-binding"}},
		)
	}
	if s.Reporter {
		objs = append(objs,
			&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.ReporterName + "-cluster-reader"}},
			&admissionv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: constants.ReporterName}},
			&admissionv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.ReporterName}},
		)
	}
	if s.Dashboard {
		objs = append(objs,
			&admissionv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardName + "-single-replica"}},
			&admissionv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardName + "-single-replica"}},
			&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: constants.DashboardName + "-auth-delegator"}},
		)
	}
	return objs
}
