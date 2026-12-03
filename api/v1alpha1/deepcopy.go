package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Hand-written deepcopy functions (equivalent to controller-gen output).

func (in *RepoSpec) DeepCopyInto(out *RepoSpec) { *out = *in }

func (in *RepoSpec) DeepCopy() *RepoSpec {
	if in == nil {
		return nil
	}
	out := new(RepoSpec)
	in.DeepCopyInto(out)
	return out
}

func (in *DevEnvironmentSpec) DeepCopyInto(out *DevEnvironmentSpec) {
	*out = *in
	if in.Repo != nil {
		out.Repo = in.Repo.DeepCopy()
	}
}

func (in *DevEnvironmentSpec) DeepCopy() *DevEnvironmentSpec {
	if in == nil {
		return nil
	}
	out := new(DevEnvironmentSpec)
	in.DeepCopyInto(out)
	return out
}

func (in *DevEnvironmentStatus) DeepCopyInto(out *DevEnvironmentStatus) {
	*out = *in
	if in.ExpiresAt != nil {
		out.ExpiresAt = in.ExpiresAt.DeepCopy()
	}
	if in.Conditions != nil {
		out.Conditions = make([]metav1.Condition, len(in.Conditions))
		for i := range in.Conditions {
			in.Conditions[i].DeepCopyInto(&out.Conditions[i])
		}
	}
}

func (in *DevEnvironmentStatus) DeepCopy() *DevEnvironmentStatus {
	if in == nil {
		return nil
	}
	out := new(DevEnvironmentStatus)
	in.DeepCopyInto(out)
	return out
}

func (in *DevEnvironment) DeepCopyInto(out *DevEnvironment) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	in.Spec.DeepCopyInto(&out.Spec)
	in.Status.DeepCopyInto(&out.Status)
}

func (in *DevEnvironment) DeepCopy() *DevEnvironment {
	if in == nil {
		return nil
	}
	out := new(DevEnvironment)
	in.DeepCopyInto(out)
	return out
}

func (in *DevEnvironment) DeepCopyObject() runtime.Object {
	if c := in.DeepCopy(); c != nil {
		return c
	}
	return nil
}

func (in *DevEnvironmentList) DeepCopyInto(out *DevEnvironmentList) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items != nil {
		out.Items = make([]DevEnvironment, len(in.Items))
		for i := range in.Items {
			in.Items[i].DeepCopyInto(&out.Items[i])
		}
	}
}

func (in *DevEnvironmentList) DeepCopy() *DevEnvironmentList {
	if in == nil {
		return nil
	}
	out := new(DevEnvironmentList)
	in.DeepCopyInto(out)
	return out
}

func (in *DevEnvironmentList) DeepCopyObject() runtime.Object {
	if c := in.DeepCopy(); c != nil {
		return c
	}
	return nil
}
