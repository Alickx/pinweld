package app

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestTrayRegistrationRetriesUntilExplorerAccepts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		status := int32(-1)
		attempts := 0
		go watchTrayRegistration(ctx, func() int32 { return status }, func() {
			attempts++
			if attempts == 3 {
				status = 0 // S_OK, Explorer accepted the last add.
			}
		})
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if attempts != 3 {
			t.Fatalf("got %d add attempts, want 3", attempts)
		}
	})
}

func TestTrayRegistrationRecoversAfterMissedBroadcast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var status atomic.Int32
		status.Store(1) // S_FALSE, the overflow flyout is closed.
		attempts := 0
		go watchTrayRegistration(ctx, status.Load, func() {
			attempts++
			status.Store(1) // The restored icon is still in the overflow.
		})
		time.Sleep(time.Minute)
		synctest.Wait()
		if attempts != 0 {
			t.Fatal("attempted to restore a registered overflow icon")
		}
		status.Store(-1) // Explorer lost the registration without notifying the app.
		time.Sleep(time.Minute)
		synctest.Wait()
		if attempts != 1 {
			t.Fatalf("got %d add attempts after Explorer lost the icon, want 1", attempts)
		}
	})
}

func TestTrayRegistrationStopsDuringCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		watchTrayRegistration(ctx, func() int32 {
			cancel() // The app quit while the shell query was outstanding.
			return -1
		}, func() { t.Error("attempted to restore an icon after quit") })
	})
}
