package bridge

import (
	"context"
	"os/exec"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

func trayUpdates(ctx context.Context, update func()) (func(), error) {
	dispatch, err := ffi.LoadLibrary("/usr/lib/system/libdispatch.dylib")
	if err != nil {
		return nil, err
	}
	// dispatch_get_main_queue is inline in the SDK and returns this queue.
	queue, err := ffi.GetSymbol(dispatch, "_dispatch_main_q")
	if err != nil {
		return nil, err
	}
	async, err := ffi.GetSymbol(dispatch, "dispatch_async_f")
	if err != nil {
		return nil, err
	}
	var cif types.CallInterface
	pointer := types.PointerTypeDescriptor
	if err := ffi.PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{pointer, pointer, pointer}); err != nil {
		return nil, err
	}
	var scheduled atomic.Bool
	callback := ffi.NewCallback(func(_ uintptr) {
		scheduled.Store(false)
		update()
	})
	schedule := func() {
		if scheduled.CompareAndSwap(false, true) {
			var arg unsafe.Pointer
			_, _ = ffi.CallFunction(&cif, async, nil,
				[]unsafe.Pointer{unsafe.Pointer(&queue), unsafe.Pointer(&arg), unsafe.Pointer(&callback)})
		}
	}
	timer, stop := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-timer.Done():
				schedule()
				return
			case <-ticker.C:
				schedule()
			}
		}
	}()
	return stop, nil
}

func openProjectURL(ctx context.Context, url string) error {
	return exec.CommandContext(ctx, "/usr/bin/open", url).Run()
}
