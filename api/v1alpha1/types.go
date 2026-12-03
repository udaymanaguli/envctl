package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Lifecycle phases reported in status.phase.
const (
	PhasePending = "Pending"
	PhaseReady   = "Ready"
	PhaseFailed  = "Failed"
)

// RepoSpec points at a Git repository that Argo CD should deploy into the environment.
type RepoSpec struct {
	URL      string `json:"url"`
	Path     string `json:"path,omitempty"`
	Revision string `json:"revision,omitempty"`
}

// DevEnvironmentSpec is the desired state of a self-service environment.
type DevEnvironmentSpec struct {
	// Owner is the user who gets admin rights inside the environment namespace.
	Owner string `json:"owner"`
	// Size selects the resource quota: small or medium.
	Size string `json:"size,omitempty"`
	// TTL is how long the environment lives, measured from creation.
	TTL metav1.Duration `json:"ttl"`
	// Repo optionally creates an Argo CD Application deploying this repo into the namespace.
	Repo *RepoSpec `json:"repo,omitempty"`
}

// DevEnvironmentStatus is the observed state.
type DevEnvironmentStatus struct {
	Phase      string             `json:"phase,omitempty"`
	Namespace  string             `json:"namespace,omitempty"`
	ExpiresAt  *metav1.Time       `json:"expiresAt,omitempty"`
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// DevEnvironment is a cluster-scoped request for an isolated dev environment.
type DevEnvironment struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DevEnvironmentSpec   `json:"spec,omitempty"`
	Status DevEnvironmentStatus `json:"status,omitempty"`
}

// DevEnvironmentList is a list of DevEnvironment.
type DevEnvironmentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DevEnvironment `json:"items"`
}

func init() {
	SchemeBuilder.Register(&DevEnvironment{}, &DevEnvironmentList{})
}
