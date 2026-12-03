package controller

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
)

func TestSizeFor(t *testing.T) {
	tests := []struct {
		name    string
		size    string
		wantCPU string
		wantPod string
		wantErr bool
	}{
		{name: "default is small", size: "", wantCPU: "2", wantPod: "20"},
		{name: "small", size: "small", wantCPU: "2", wantPod: "20"},
		{name: "medium", size: "medium", wantCPU: "4", wantPod: "50"},
		{name: "unknown", size: "huge", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SizeFor(tt.size)
			if (err != nil) != tt.wantErr {
				t.Fatalf("SizeFor(%q) error = %v, wantErr %v", tt.size, err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			cpu := got[corev1.ResourceRequestsCPU]
			if cpu.String() != tt.wantCPU {
				t.Errorf("requests.cpu = %s, want %s", cpu.String(), tt.wantCPU)
			}
			pods := got[corev1.ResourcePods]
			if pods.String() != tt.wantPod {
				t.Errorf("pods = %s, want %s", pods.String(), tt.wantPod)
			}
		})
	}
}

func TestValidateTTL(t *testing.T) {
	tests := []struct {
		name    string
		ttl     time.Duration
		wantErr bool
	}{
		{"zero", 0, true},
		{"too short", 30 * time.Second, true},
		{"minimum", MinTTL, false},
		{"two days", 48 * time.Hour, false},
		{"maximum", MaxTTL, false},
		{"too long", MaxTTL + time.Hour, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateTTL(tt.ttl); (err != nil) != tt.wantErr {
				t.Errorf("ValidateTTL(%s) error = %v, wantErr %v", tt.ttl, err, tt.wantErr)
			}
		})
	}
}

func TestExpiresAt(t *testing.T) {
	created := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	got := ExpiresAt(created, 48*time.Hour)
	want := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("ExpiresAt = %s, want %s", got, want)
	}
}

func TestNamespaceName(t *testing.T) {
	if got := NamespaceName("payments"); got != "env-payments" {
		t.Errorf("NamespaceName = %q, want env-payments", got)
	}
}
