//go:build cgo

package robotgo

import (
	"errors"
	"testing"
	"time"
)

func TestCheckedQuartzEndpointObservationsAreBounded(t *testing.T) {
	miss := errors.New("fixture: not at endpoint")
	for _, tc := range []struct {
		name        string
		settles     int
		permanent   error
		wantSamples int
		wantErr     error
	}{
		{name: "eventually observed", settles: 3, wantSamples: 3},
		{name: "never observed", wantSamples: 20, wantErr: miss},
		{name: "permission denied", permanent: ErrPermissionDenied, wantSamples: 1, wantErr: ErrPermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var samples, waits int
			err := observeQuartzEndpoint(func() (bool, error) {
				samples++
				if tc.permanent != nil {
					return false, tc.permanent
				}
				if samples == tc.settles {
					return false, nil
				}
				return true, miss
			}, func(interval time.Duration) {
				waits++
				if interval <= 0 {
					t.Fatal("observation poll interval must be positive")
				}
			})
			if samples != tc.wantSamples || waits != samples-1 || !errors.Is(err, tc.wantErr) {
				t.Fatalf("samples=%d waits=%d err=%v; want %d samples and %v", samples, waits, err, tc.wantSamples, tc.wantErr)
			}
		})
	}
}
