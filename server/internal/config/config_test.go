package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultStorageRootLayouts(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"source_or_official", filepath.Join("/www", "cloudpan", "server", "data"), filepath.Join("/www", "cloudpan", "storage")},
		{"binary_release", filepath.Join("/opt", "cloudpan", "data"), filepath.Join("/opt", "cloudpan", "storage")},
		{"custom_data", filepath.Join("/srv", "cp-custom"), filepath.Join("/srv", "storage")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DefaultStorageRoot(tc.data); got != tc.want {
				t.Fatalf("DefaultStorageRoot(%q)=%q want %q", tc.data, got, tc.want)
			}
			if got := DefaultLocalDiskRoot(tc.data, "C"); got != filepath.Join(tc.want, "c") {
				t.Fatalf("DefaultLocalDiskRoot=%q want %q", got, filepath.Join(tc.want, "c"))
			}
		})
	}
}
