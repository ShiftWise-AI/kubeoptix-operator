package operands

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	shiftwisev1alpha1 "github.com/ShiftWise-AI/kubeoptix-operator/api/v1alpha1"
	"github.com/ShiftWise-AI/kubeoptix-operator/internal/constants"
)

type failingRandomReader struct {
	calls int
	err   error
}

func (r *failingRandomReader) Read([]byte) (int, error) { r.calls++; return 0, r.err }

func TestRandomAlphanumReadFailure(t *testing.T) {
	failure := errors.New("random source unavailable")
	for _, source := range []io.Reader{
		&failingRandomReader{err: failure},
		io.MultiReader(bytes.NewReader([]byte{1, 2, 3}), &failingRandomReader{err: failure}),
	} {
		got, err := randomAlphanum(24, source)
		if !errors.Is(err, failure) || got != "" {
			t.Fatalf("expected empty result and source error, got length %d, error %v", len(got), err)
		}
	}
	got, err := randomAlphanum(24, bytes.NewReader([]byte{1, 2, 3}))
	if !errors.Is(err, io.ErrUnexpectedEOF) || got != "" {
		t.Fatalf("expected empty result on short read, got length %d, error %v", len(got), err)
	}
}

func TestRandomBase64(t *testing.T) {
	t.Parallel()
	value, err := randomBase64(32, bytes.NewReader(bytes.Repeat([]byte{42}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("generated key is not a Base64-encoded 32-byte value: %d bytes, %v", len(decoded), err)
	}
	_, err = randomBase64(32, bytes.NewReader([]byte{1}))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short random source error = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

func TestReconcileStorageSecretPreservesAndValidatesKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	owner := newShiftWise()
	owner.UID = "owner-uid"
	settings := FromCR(owner)

	t.Run("stable after repeated reconciliation", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(scheme).Build()
		for i := 0; i < 2; i++ {
			if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err != nil {
				t.Fatal(err)
			}
		}
		secret := &corev1.Secret{}
		key := client.ObjectKey{Name: constants.StorageSecretName, Namespace: settings.Namespace}
		if err := c.Get(ctx, key, secret); err != nil {
			t.Fatal(err)
		}
		value := secret.StringData[constants.StorageKey]
		decoded, err := base64.StdEncoding.DecodeString(value)
		if err != nil || len(decoded) != 32 {
			t.Fatalf("stored key is invalid: %d bytes, %v", len(decoded), err)
		}
		if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err != nil {
			t.Fatal(err)
		}
		again := &corev1.Secret{}
		if err := c.Get(ctx, key, again); err != nil {
			t.Fatal(err)
		}
		if again.StringData[constants.StorageKey] != value {
			t.Fatal("storage key changed during reconciliation")
		}
	})

	for _, tc := range []struct {
		name string
		data map[string][]byte
	}{
		{name: "missing key"},
		{name: "malformed key", data: map[string][]byte{constants.StorageKey: []byte("not-base64")}},
		{name: "wrong key length", data: map[string][]byte{constants.StorageKey: []byte(base64.StdEncoding.EncodeToString([]byte("short")))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			existing := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: constants.StorageSecretName, Namespace: settings.Namespace},
				Data:       tc.data,
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()
			if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err == nil {
				t.Fatal("invalid storage secret was accepted")
			}
			got := &corev1.Secret{}
			if err := c.Get(ctx, client.ObjectKeyFromObject(existing), got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Data, tc.data) {
				t.Fatal("invalid storage secret was replaced or modified")
			}
		})
	}

	t.Run("removes installation owner reference", func(t *testing.T) {
		existing := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      constants.StorageSecretName,
				Namespace: settings.Namespace,
				OwnerReferences: []metav1.OwnerReference{{
					UID: owner.UID,
				}},
			},
			Data: map[string][]byte{
				constants.StorageKey: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))),
			},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()
		if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err != nil {
			t.Fatal(err)
		}
		got := &corev1.Secret{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(existing), got); err != nil {
			t.Fatal(err)
		}
		if len(got.OwnerReferences) != 0 {
			t.Fatal("persistent storage Secret remains owned by the installation")
		}
	})

	t.Run("existing file-backed data requires restored key", func(t *testing.T) {
		claim := &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: settings.ClaimName, Namespace: settings.Namespace},
		}
		workload := &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{Name: constants.ConfigurationsName, Namespace: settings.Namespace},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(claim, workload).Build()
		if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err == nil {
			t.Fatal("missing key was generated for existing file-backed data")
		}
	})

	t.Run("legacy database workload can receive key", func(t *testing.T) {
		claim := &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: settings.ClaimName, Namespace: settings.Namespace},
		}
		workload := configurationsSTS(settings, nil)
		workload.Spec.Template.Spec.Volumes = nil
		workload.Spec.Template.Spec.Containers[0].VolumeMounts = nil
		workload.Spec.Template.Spec.Containers[0].EnvFrom = []corev1.EnvFromSource{envFromSecret(settings.PostgresSecret)}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(claim, workload).Build()
		if err := ReconcileConfigurationsStorageSecret(ctx, c, scheme, owner, settings); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReconcileGeneratedSecrets(t *testing.T) {
	for _, kind := range []struct {
		name, field string
		template    func(Settings, map[string]string) *corev1.Secret
	}{
		{"postgres", "POSTGRESQL_PASSWORD", postgresSecret},
		{"oauth", "session_secret", dashboardOAuthSecret},
		{"runtime", constants.RuntimeTokenKey, func(s Settings, ls map[string]string) *corev1.Secret {
			return &corev1.Secret{
				ObjectMeta: objectMeta(constants.RuntimeSecretName, s.Namespace, ls),
				Type:       corev1.SecretTypeOpaque,
			}
		}},
	} {
		t.Run(kind.name, func(t *testing.T) {
			for _, scenario := range []string{"create", "random failure", "partial random failure", "existing", "get failure", "create failure", "concurrent create"} {
				t.Run(scenario, func(t *testing.T) {
					ctx := context.Background()
					scheme := runtime.NewScheme()
					if err := corev1.AddToScheme(scheme); err != nil {
						t.Fatal(err)
					}
					if err := shiftwisev1alpha1.AddToScheme(scheme); err != nil {
						t.Fatal(err)
					}
					owner := newShiftWise()
					owner.Name = "a" // The removed OAuth fallback also panicked for short instance names.
					owner.UID = "owner-uid"
					secret := kind.template(FromCR(owner), map[string]string{"test": "secret"})
					key := client.ObjectKeyFromObject(secret)
					failure := errors.New("random source unavailable")
					failingSource := &failingRandomReader{err: failure}
					var source io.Reader = bytes.NewReader(bytes.Repeat([]byte{42}, 24))
					var wantErr error
					existing := secret.DeepCopy()
					existing.Data = map[string][]byte{kind.field: []byte("existing-credential")}
					existing.StringData = nil
					builder := fake.NewClientBuilder().WithScheme(scheme)
					switch scenario {
					case "random failure":
						source = failingSource
						wantErr = failure
					case "partial random failure":
						source = io.MultiReader(bytes.NewReader([]byte{1, 2, 3}), failingSource)
						wantErr = failure
					case "existing":
						builder = builder.WithObjects(existing)
						source = failingSource
					case "get failure":
						wantErr = apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, key.Name, errors.New("denied"))
						builder = builder.WithInterceptorFuncs(interceptor.Funcs{Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
							return wantErr
						}})
						source = failingSource
					case "create failure":
						wantErr = apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, key.Name, errors.New("denied"))
						builder = builder.WithInterceptorFuncs(interceptor.Funcs{Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error { return wantErr }})
					case "concurrent create":
						builder = builder.WithInterceptorFuncs(interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
							if err := c.Create(ctx, existing); err != nil {
								return err
							}
							return apierrors.NewAlreadyExists(schema.GroupResource{Resource: "secrets"}, obj.GetName())
						}})
					}
					c := builder.Build()
					err := reconcileGeneratedSecret(ctx, c, scheme, owner, secret, kind.field, source)
					if !errors.Is(err, wantErr) {
						t.Fatalf("error = %v, want %v", err, wantErr)
					}
					if scenario == "existing" || scenario == "get failure" {
						if failingSource.calls != 0 {
							t.Fatal("randomness requested before confirming Secret is missing")
						}
					}
					if scenario == "get failure" {
						return
					}
					got := &corev1.Secret{}
					getErr := c.Get(ctx, key, got)
					if wantErr != nil {
						if !apierrors.IsNotFound(getErr) {
							t.Fatalf("failed reconciliation must not create a secret: %v", getErr)
						}
						if errors.Is(err, failure) && !strings.Contains(err.Error(), key.Name) {
							t.Fatal("generation error lacks secret context")
						}
						return
					}
					if getErr != nil {
						t.Fatal(getErr)
					}
					if scenario == "existing" || scenario == "concurrent create" {
						if !reflect.DeepEqual(got.Data, existing.Data) || !reflect.DeepEqual(got.StringData, existing.StringData) {
							t.Fatal("existing credentials were changed")
						}
						return
					}
					// The fake client retains StringData instead of converting it into Data.
					credential := got.StringData[kind.field]
					if len(credential) != 24 {
						t.Fatalf("credential length = %d, want 24", len(credential))
					}
					for _, ch := range credential {
						if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", ch) {
							t.Fatal("credential contains a non-alphanumeric character")
						}
					}
					if got.Type != corev1.SecretTypeOpaque || got.Labels["test"] != "secret" {
						t.Fatal("secret metadata changed")
					}
					if len(got.OwnerReferences) != 1 || got.OwnerReferences[0].UID != owner.UID {
						t.Fatal("missing owner reference")
					}
					if kind.name == "postgres" {
						s := FromCR(owner)
						if got.StringData["POSTGRESQL_USER"] != s.PostgresUser || got.StringData["POSTGRESQL_DATABASE"] != s.PostgresDatabase {
							t.Fatal("postgres connection fields changed")
						}
					}
				})
			}
		})
	}
}
