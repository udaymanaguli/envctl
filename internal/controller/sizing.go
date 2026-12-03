package controller

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// TTL bounds enforced by the controller.
const (
	MinTTL = 1 * time.Minute
	MaxTTL = 30 * 24 * time.Hour
)

// SizeFor returns the ResourceQuota hard limits for a size name.
// An empty name defaults to "small".
func SizeFor(size string) (corev1.ResourceList, error) {
	switch size {
	case "", "small":
		return corev1.ResourceList{
			corev1.ResourceRequestsCPU:    resource.MustParse("2"),
			corev1.ResourceRequestsMemory: resource.MustParse("4Gi"),
			corev1.ResourceLimitsCPU:      resource.MustParse("4"),
			corev1.ResourceLimitsMemory:   resource.MustParse("8Gi"),
			corev1.ResourcePods:           resource.MustParse("20"),
		}, nil
	case "medium":
		return corev1.ResourceList{
			corev1.ResourceRequestsCPU:    resource.MustParse("4"),
			corev1.ResourceRequestsMemory: resource.MustParse("8Gi"),
			corev1.ResourceLimitsCPU:      resource.MustParse("8"),
			corev1.ResourceLimitsMemory:   resource.MustParse("16Gi"),
			corev1.ResourcePods:           resource.MustParse("50"),
		}, nil
	default:
		return nil, fmt.Errorf("unknown size %q (want small or medium)", size)
	}
}

// ValidateTTL checks a TTL is within [MinTTL, MaxTTL].
func ValidateTTL(ttl time.Duration) error {
	if ttl < MinTTL {
		return fmt.Errorf("ttl %s is below the minimum of %s", ttl, MinTTL)
	}
	if ttl > MaxTTL {
		return fmt.Errorf("ttl %s is above the maximum of %s", ttl, MaxTTL)
	}
	return nil
}

// ExpiresAt returns the moment an environment created at `created` expires.
func ExpiresAt(created time.Time, ttl time.Duration) time.Time {
	return created.Add(ttl)
}

// NamespaceName returns the namespace backing an environment.
func NamespaceName(envName string) string {
	return "env-" + envName
}
