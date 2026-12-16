package platform

import (
	"desktophub/internal/capture"
	"errors"
	"fmt"
	"image"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows SDK mfapi.h, mfobjects.h and mfreadwrite.h. Keep all COM references,
// MFStartup and MFShutdown on the recording worker's locked MTA thread.
// Resolve at use time so Windows N / stripped cloud images can still take PNGs.
var (
	mfplat       = windows.NewLazySystemDLL("mfplat.dll")
	mfstart      = mfplat.NewProc("MFStartup")
	mfstop       = mfplat.NewProc("MFShutdown")
	mfType       = mfplat.NewProc("MFCreateMediaType")
	mfAttributes = mfplat.NewProc("MFCreateAttributes")
	mfSample     = mfplat.NewProc("MFCreateSample")
	mfBuffer     = mfplat.NewProc("MFCreateMemoryBuffer")
	mfWriter     = windows.NewLazySystemDLL("mfreadwrite.dll").NewProc("MFCreateSinkWriterFromURL")
)

func startMedia() (func(), error) {
	for _, p := range []*windows.LazyProc{mfstart, mfstop, mfType, mfSample, mfBuffer, mfWriter, mfAttributes} {
		if p.Find() != nil {
			return nil, errors.New("缺少 Windows Media Foundation 组件，此系统无法录制 MP4")
		}
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
		return nil, fmt.Errorf("录屏线程初始化失败 %w", err)
	}
	r, _, _ := mfstart.Call(0x20070, 0)
	if err := mfResult("MFStartup", r); err != nil {
		windows.CoUninitialize()
		return nil, err
	}
	return func() { mfstop.Call(); windows.CoUninitialize() }, nil
}

func mfResult(where string, r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("MP4 编码失败 %s (0x%08X)，请检查系统 H.264 编码器、选区尺寸和磁盘空间", where, uint32(r))
	}
	return nil
}

type mfObject struct{ vt *[48]uintptr }

//go:uintptrescapes
func (o *mfObject) call(method int, name string, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vt[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return mfResult(name, r)
}
func (o *mfObject) release() {
	syscall.SyscallN(o.vt[2], uintptr(unsafe.Pointer(o)))
}

func mfGUID(s string) windows.GUID {
	id, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return id
}

func (o *mfObject) setGUID(key, value string) error {
	k, v := mfGUID(key), mfGUID(value)
	return o.call(24, "SetGUID", uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&v)))
}

func (o *mfObject) set(key string, method int, value uintptr) error {
	id := mfGUID(key)
	return o.call(method, "SetUINT", uintptr(unsafe.Pointer(&id)), value)
}

func mediaType(size image.Point, fps int, encoded bool) (*mfObject, error) {
	var t *mfObject
	r, _, _ := mfType.Call(uintptr(unsafe.Pointer(&t)))
	if err := mfResult("MFCreateMediaType", r); err != nil {
		return nil, err
	}
	subtype := "3231564e-0000-0010-8000-00aa00389b71" // NV12
	if encoded {
		subtype = "34363248-0000-0010-8000-00aa00389b71"
	} // H264
	// IMFAttributes::SetUINT32 = 21, SetUINT64 = 22 on Windows amd64.
	attrs := []error{
		t.setGUID("48eba18e-f8c9-4687-bf11-0a74c9f96a8f", "73646976-0000-0010-8000-00aa00389b71"), // Video
		t.setGUID("f7e34c9a-42e8-4714-b74b-cb29d72c35e5", subtype),
		t.set("e2724bb8-e676-4806-b4b2-a8d6efb44ccd", 21, 2), // progressive
		t.set("1652c33d-d6b2-4012-b834-72030849a37d", 22, uintptr(size.X)<<32|uintptr(size.Y)),
		t.set("c459a2e8-3d2c-4e44-b132-fee5156c7bb0", 22, uintptr(fps)<<32|1),
		t.set("c6376a1e-8d0a-4027-be45-6d9a0ad39bb6", 22, 1<<32|1), // square pixels
	}
	if encoded {
		rate := min(32_000_000, max(800_000, size.X*size.Y*fps/6))
		attrs = append(attrs, t.set("20332624-fb0d-4d9e-bd0d-cbf6786c102e", 21, uintptr(rate)),
			t.set("ad76a80b-2d5c-4e0b-b375-64e520137036", 21, 77)) // Main profile
	}
	for _, err := range attrs {
		if err != nil {
			t.release()
			return nil, err
		}
	}
	return t, nil
}

type mp4Writer struct {
	sink       *mfObject
	stream     uint32
	frameBytes int
}

func newMP4(path string, size image.Point, fps int) (*mp4Writer, error) {
	w := &mp4Writer{frameBytes: size.X * size.Y * 3 / 2}
	var attrs *mfObject
	hr, _, _ := mfAttributes.Call(uintptr(unsafe.Pointer(&attrs)), 1)
	if err := mfResult("MFCreateAttributes", hr); err != nil {
		return nil, err
	}
	defer attrs.release()
	// MF_LOW_LATENCY reduces queued frames for interactive capture.
	if err := attrs.set("9c27891a-ed7a-40e1-88e8-b22727a024ee", 21, 1); err != nil {
		return nil, err
	}
	r, _, _ := mfWriter.Call(uintptr(unsafe.Pointer(str(path))), 0, uintptr(unsafe.Pointer(attrs)), uintptr(unsafe.Pointer(&w.sink)))
	if err := mfResult("MFCreateSinkWriterFromURL", r); err != nil {
		return nil, err
	}
	err := w.configure(size, fps)
	if err != nil {
		w.sink.release()
		return nil, err
	}
	return w, nil
}
func (w *mp4Writer) configure(size image.Point, fps int) error {
	out, err := mediaType(size, fps, true)
	if err != nil {
		return err
	}
	defer out.release()
	if err = w.sink.call(3, "AddStream", uintptr(unsafe.Pointer(out)), uintptr(unsafe.Pointer(&w.stream))); err != nil {
		return err
	}
	in, err := mediaType(size, fps, false)
	if err != nil {
		return err
	}
	defer in.release()
	var tuning *mfObject
	hr, _, _ := mfAttributes.Call(uintptr(unsafe.Pointer(&tuning)), 1)
	if int32(hr) >= 0 {
		defer tuning.release()
		// Prefer two workers to bound the software encoder's per-thread
		// buffers. Retry without the hint on codecs that do not accept it.
		if tuning.set("b0c8bf60-16f7-4951-a30b-1db1609293d6", 21, 2) == nil && w.sink.call(4, "SetInputMediaType", uintptr(w.stream), uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(tuning))) == nil {
			return w.sink.call(5, "BeginWriting")
		}
	}
	if err = w.sink.call(4, "SetInputMediaType", uintptr(w.stream), uintptr(unsafe.Pointer(in)), 0); err != nil {
		return err
	}
	return w.sink.call(5, "BeginWriting")
}

func (w *mp4Writer) frame(src *surface, at, duration time.Duration) error {
	var buf, sample *mfObject
	r, _, _ := mfBuffer.Call(uintptr(w.frameBytes), uintptr(unsafe.Pointer(&buf)))
	if err := mfResult("MFCreateMemoryBuffer", r); err != nil {
		return err
	}
	defer buf.release()
	var data *byte
	if err := buf.call(3, "Lock", uintptr(unsafe.Pointer(&data)), 0, 0); err != nil {
		return err
	}
	capture.NV12(unsafe.Slice(data, w.frameBytes), src.pixels, src.size.X, src.size.Y)
	if err := buf.call(4, "Unlock"); err != nil {
		return err
	}
	if err := buf.call(6, "SetCurrentLength", uintptr(w.frameBytes)); err != nil {
		return err
	}
	r, _, _ = mfSample.Call(uintptr(unsafe.Pointer(&sample)))
	if err := mfResult("MFCreateSample", r); err != nil {
		return err
	}
	defer sample.release()
	if err := sample.call(42, "AddBuffer", uintptr(unsafe.Pointer(buf))); err != nil {
		return err
	}
	if err := sample.call(36, "SetSampleTime", uintptr(at/100)); err != nil {
		return err
	}
	if err := sample.call(38, "SetSampleDuration", uintptr(duration/100)); err != nil {
		return err
	}
	return w.sink.call(6, "WriteSample", uintptr(w.stream), uintptr(unsafe.Pointer(sample)))
}

func (w *mp4Writer) close() error {
	defer w.sink.release()
	return w.sink.call(11, "Finalize")
}
