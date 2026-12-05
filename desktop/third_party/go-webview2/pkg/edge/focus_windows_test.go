package edge

import (
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFocusBeforeControllerIsReady(t *testing.T) {
	var chromium Chromium
	chromium.Focus()
}

func TestFocusRecoversAfterRejectedRequest(t *testing.T) {
	var calls int
	var observedReason uintptr
	result := uintptr(windows.E_INVALIDARG)
	moveFocus := syscall.NewCallback(func(_ uintptr, reason uintptr) uintptr {
		calls++
		observedReason = reason
		return result
	})
	chromium := Chromium{
		controller: &ICoreWebView2Controller{
			vtbl: &_ICoreWebView2ControllerVtbl{MoveFocus: ComProc(moveFocus)},
		},
		globalErrorCallback: func(err error) { t.Errorf("fatal WebView2 error: %v", err) },
	}

	chromium.Focus()
	result = uintptr(windows.S_OK)
	chromium.Focus()

	if calls != 2 || observedReason != uintptr(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC) {
		t.Fatalf("MoveFocus called %d times, last reason %d", calls, observedReason)
	}
}
