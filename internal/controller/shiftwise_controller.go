package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/operands"
)

const requeueAfter = time.Duration(constants.ReconcileInterval) * time.Second

// ShiftWiseReconciler reconciles a ShiftWise object.
type ShiftWiseReconciler struct {
	client.Client
	Scheme    *runtime.Scheme
	APIReader client.Reader
}

// +kubebuilder:rbac:groups=shiftwise.ai,resources=shiftwises,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=shiftwise.ai,resources=shiftwises/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=shiftwise.ai,resources=shiftwises/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=services;serviceaccounts;secrets;configmaps;persistentvolumeclaims;events;pods,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=storage.k8s.io,resources=storageclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups=apps,resources=deployments;statefulsets;daemonsets;replicasets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles;clusterrolebindings;roles;rolebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles,resourceNames=cluster-reader,verbs=bind
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles,resourceNames=harvester-inventory-reader,verbs=bind;escalate
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=clusterroles,resourceNames={"system:auth-delegator"},verbs=bind
// +kubebuilder:rbac:groups=authentication.k8s.io,resources=tokenreviews,verbs=create
// +kubebuilder:rbac:groups=authorization.k8s.io,resources=subjectaccessreviews,verbs=create
// +kubebuilder:rbac:groups=policy,resources=poddisruptionbudgets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=networking.k8s.io,resources=networkpolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingadmissionpolicies;validatingadmissionpolicybindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=route.openshift.io,resources=routes,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=image.openshift.io,resources=imagestreams,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=build.openshift.io,resources=buildconfigs,verbs=get;list;watch;create;update;patch;delete

func (r *ShiftWiseReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	instance := &shiftwisev1alpha1.ShiftWise{}
	if err := r.Get(ctx, req.NamespacedName, instance); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	settings := operands.FromCR(instance)

	if !instance.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(instance, constants.Finalizer) {
			return ctrl.Result{}, nil
		}
		done, err := r.cleanup(ctx, instance, settings)
		if err != nil {
			return ctrl.Result{}, err
		}
		if !done {
			return ctrl.Result{RequeueAfter: requeueAfter}, nil
		}
		done, err = r.releaseInstallation(ctx, instance)
		if err != nil {
			return ctrl.Result{}, err
		}
		if !done {
			return ctrl.Result{RequeueAfter: requeueAfter}, nil
		}
		if controllerutil.RemoveFinalizer(instance, constants.Finalizer) {
			if err := r.Update(ctx, instance); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if err := operands.ValidateTimeZone(settings.TimeZone); err != nil {
		statusErr := r.patchStatusWithTimeZone(ctx, instance, "Error", "0/6", err.Error(), false)
		if statusErr != nil {
			return ctrl.Result{}, errors.Join(err, statusErr)
		}
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}

	if err := operands.ResolveResourceSettings(&settings, instance.Spec.Resources); err != nil {
		statusErr := r.patchStatus(ctx, instance, "Error", "0/6", err.Error())
		if statusErr != nil {
			return ctrl.Result{}, errors.Join(err, statusErr)
		}
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}

	blocked, err := r.claimInstallation(ctx, instance)
	if err != nil {
		statusErr := r.patchStatus(ctx, instance, "Error", "0/0", err.Error())
		return ctrl.Result{}, errors.Join(err, statusErr)
	}
	if blocked != "" {
		return r.rejectInstallation(ctx, instance, blocked)
	}

	if controllerutil.AddFinalizer(instance, constants.Finalizer) {
		if err := r.Update(ctx, instance); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	ctx = operands.WithInstallation(ctx, instance.UID)
	if err := operands.ReconcileNamespace(ctx, r.Client, settings); err != nil {
		return r.fail(ctx, instance, fmt.Errorf("namespace: %w", err))
	}
	if err := operands.ReconcileNetworkPolicies(ctx, r.Client, r.Scheme, instance, settings); err != nil {
		return r.fail(ctx, instance, err)
	}

	var recErr error
	if settings.Configurations {
		recErr = operands.ReconcileConfigurationsStorageSecret(ctx, r.Client, r.Scheme, instance, settings)
	}
	if settings.Harvester {
		if recErr == nil {
			recErr = operands.ReconcileHarvester(ctx, r.Client, r.Scheme, instance, settings)
		}
	}
	// Analyzer accepts the legacy settings response while a provider-aware
	// Configurations rollout is still in progress, so update it first and
	// wait for its desired revision before replacing Configurations.
	if recErr == nil && settings.Analyzer {
		recErr = operands.ReconcileAnalyzer(ctx, r.Client, r.Scheme, instance, settings)
	}
	rolloutReady := true
	if recErr == nil && settings.Configurations {
		rolloutReady, recErr = operands.ProviderRolloutReady(ctx, r.Client, settings)
	}
	if recErr == nil && rolloutReady && settings.Configurations {
		recErr = operands.ReconcileConfigurations(ctx, r.Client, r.Scheme, instance, settings)
	}
	if recErr == nil && settings.CoreAI {
		recErr = operands.ReconcileCoreAI(ctx, r.Client, r.Scheme, instance, settings)
	}
	if recErr == nil && settings.Reporter {
		recErr = operands.ReconcileReporter(ctx, r.Client, r.Scheme, instance, settings)
	}
	if recErr == nil && settings.Dashboard {
		recErr = operands.ReconcileDashboard(ctx, r.Client, r.Scheme, instance, settings)
	}

	ready, desired, readyErr := operands.ReadyCount(ctx, r.Client, settings)
	recErr = errors.Join(recErr, readyErr)
	phase := operands.Phase(ready, desired, recErr)
	message := "reconciled KubeOptix inventory"
	if recErr != nil {
		message = recErr.Error()
		log.Error(recErr, "reconciliation failed")
	} else {
		log.Info("reconciled ShiftWise", "namespace", settings.Namespace, "phase", phase, "ready", operands.ReadyString(ready, desired))
	}
	if err := r.patchStatus(ctx, instance, phase, operands.ReadyString(ready, desired), message); err != nil {
		return ctrl.Result{}, err
	}
	if readyErr != nil {
		return ctrl.Result{}, recErr
	}
	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

func (r *ShiftWiseReconciler) rejectInstallation(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, message string) (ctrl.Result, error) {
	if err := r.patchStatus(ctx, instance, "Error", "0/0", message); err != nil {
		return ctrl.Result{}, fmt.Errorf("update installation error status: %w", err)
	}
	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

func (r *ShiftWiseReconciler) fail(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, recErr error) (ctrl.Result, error) {
	_ = r.patchStatus(ctx, instance, "Error", "0/0", recErr.Error())
	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

func (r *ShiftWiseReconciler) patchStatus(ctx context.Context, instance *shiftwisev1alpha1.ShiftWise, phase, ready, message string) error {
	return r.patchStatusWithTimeZone(ctx, instance, phase, ready, message, true)
}

func (r *ShiftWiseReconciler) patchStatusWithTimeZone(
	ctx context.Context,
	instance *shiftwisev1alpha1.ShiftWise,
	phase, ready, message string,
	timeZoneValid bool,
) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		latest := &shiftwisev1alpha1.ShiftWise{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(instance), latest); err != nil {
			return err
		}
		changed := latest.Status.Phase != phase || latest.Status.ReadyComponents != ready ||
			latest.Status.Message != message || latest.Status.ObservedGeneration != latest.Generation
		conditionStatus := metav1.ConditionFalse
		if phase == "Ready" {
			conditionStatus = metav1.ConditionTrue
		}
		if apimeta.SetStatusCondition(&latest.Status.Conditions, metav1.Condition{
			Type:               "Ready",
			Status:             conditionStatus,
			Reason:             phase,
			Message:            message,
			ObservedGeneration: latest.Generation,
		}) {
			changed = true
		}
		invalidTimeZoneStatus := metav1.ConditionFalse
		invalidTimeZoneReason := "ValidTimeZone"
		invalidTimeZoneMessage := fmt.Sprintf("spec.timeZone resolved to a valid IANA time zone %q", operands.FromCR(latest).TimeZone)
		if !timeZoneValid {
			invalidTimeZoneStatus = metav1.ConditionTrue
			invalidTimeZoneReason = "InvalidTimeZone"
			invalidTimeZoneMessage = message
		}
		if apimeta.SetStatusCondition(&latest.Status.Conditions, metav1.Condition{
			Type:               "InvalidTimeZone",
			Status:             invalidTimeZoneStatus,
			Reason:             invalidTimeZoneReason,
			Message:            invalidTimeZoneMessage,
			ObservedGeneration: latest.Generation,
		}) {
			changed = true
		}
		if !changed {
			return nil
		}
		latest.Status.Phase = phase
		latest.Status.ReadyComponents = ready
		latest.Status.Message = message
		latest.Status.ObservedGeneration = latest.Generation
		return r.Status().Update(ctx, latest)
	})
}

func (r *ShiftWiseReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&shiftwisev1alpha1.ShiftWise{}).
		Owns(&appsv1.StatefulSet{}).
		Owns(&corev1.Service{}).
		Owns(&networkingv1.NetworkPolicy{}).
		Named("shiftwise").
		Complete(r)
}
