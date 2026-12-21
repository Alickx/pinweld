package app

import (
	"context"
	"time"
)

const mainTrayID = "main"

// watchTrayRegistration checks shortly after the asynchronous Windows tray add.
// Once registered, the occasional check covers a missed TaskbarCreated broadcast.
func watchTrayRegistration(ctx context.Context, status func() int32, restore func()) {
	const firstCheck = time.Second
	const regularCheck = 30 * time.Second
	retry := firstCheck
	timer := time.NewTimer(firstCheck)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		// Shell_NotifyIconGetRect can return S_FALSE with an empty rectangle
		// for a registered icon in the closed overflow flyout.
		if status() >= 0 {
			retry = firstCheck
			timer.Reset(regularCheck)
			continue
		}
		if ctx.Err() != nil {
			return
		}
		restore()
		timer.Reset(retry)
		retry = min(2*retry, regularCheck)
	}
}
