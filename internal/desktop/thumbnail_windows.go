// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Thumbnails come from Windows itself, the same ones Explorer shows. That covers
// HEIC and videos, which neither Go nor the web view can decode.
var (
	iidImageFactory = syscall.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f,
		Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}

	thumbOnce sync.Once
	thumbJobs = make(chan thumbJob)
)

type thumbJob struct {
	path string
	done chan thumbResult
}

type thumbResult struct {
	jpeg []byte
	err  error
}

const (
	thumbSize = 384
	// A decoder that hangs must not hold up the rest of the window.
	thumbTimeout = 20 * time.Second
)

var errThumbTimeout = errors.New("no thumbnail in time")

// Thumbnail returns a small picture of a photo or video as a JPEG.
func (*Shell) Thumbnail(path string) ([]byte, error) {
	thumbOnce.Do(func() {
		for range 2 { // enough to fill the window quickly without slowing a transfer
			go func() {
				runtime.LockOSThread() // COM belongs to the thread that initialised it
				const apartmentThreaded = 2
				pCoInit.Call(0, apartmentThreaded)
				for j := range thumbJobs {
					b, err := shellThumbnail(j.path)
					j.done <- thumbResult{b, err}
				}
			}()
		}
	})
	j := thumbJob{path, make(chan thumbResult, 1)}
	timeout := time.After(thumbTimeout)
	select {
	case thumbJobs <- j:
	case <-timeout:
		return nil, errThumbTimeout
	}
	select {
	case r := <-j.done:
		return r.jpeg, r.err
	case <-timeout:
		return nil, errThumbTimeout
	}
}

// comObject is the memory layout of a COM interface pointer.
type comObject struct{ vtbl *[8]uintptr }

func shellThumbnail(path string) ([]byte, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var item *comObject
	if hr, _, _ := pParseItem.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidImageFactory)),
		uintptr(unsafe.Pointer(&item))); int32(hr) < 0 || item == nil {
		return nil, syscall.Errno(uint32(hr))
	}
	defer syscall.SyscallN(item.vtbl[2], uintptr(unsafe.Pointer(item))) // Release
	const biggerSizeOK, thumbnailOnly = 1, 8
	var bmp uintptr
	size := uintptr(thumbSize) | uintptr(thumbSize)<<32 // SIZE is passed by value
	if hr, _, _ := syscall.SyscallN(item.vtbl[3], uintptr(unsafe.Pointer(item)), size, biggerSizeOK|thumbnailOnly,
		uintptr(unsafe.Pointer(&bmp))); int32(hr) < 0 || bmp == 0 {
		return nil, syscall.Errno(uint32(hr))
	}
	defer pDeleteObject.Call(bmp)

	var info struct {
		kind, width, height, widthBytes int32
		planes, bits                    uint16
		data                            uintptr
	}
	if r, _, _ := pGetObject.Call(bmp, unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info))); r == 0 ||
		info.width <= 0 || info.height <= 0 || info.width > 4096 || info.height > 4096 {
		return nil, errors.New("bad thumbnail bitmap")
	}
	header := struct {
		size          uint32
		width, height int32
		planes, bits  uint16
		rest          [6]uint32
		colors        [4]uint32
	}{size: 40, width: info.width, height: -info.height, planes: 1, bits: 32} // negative: top row first
	img := image.NewRGBA(image.Rect(0, 0, int(info.width), int(info.height)))
	dc, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, dc)
	if r, _, _ := pGetDIBits.Call(dc, bmp, 0, uintptr(info.height), uintptr(unsafe.Pointer(&img.Pix[0])),
		uintptr(unsafe.Pointer(&header)), 0); r == 0 {
		return nil, errors.New("cannot read thumbnail bitmap")
	}
	alpha := false
	for i := 3; i < len(img.Pix); i += 4 {
		alpha = alpha || img.Pix[i] != 0
	}
	for i := 0; i < len(img.Pix); i += 4 {
		px := img.Pix[i : i+4]
		px[0], px[2] = px[2], px[0] // BGRA to RGBA
		if alpha {                  // premultiplied: put it on white
			for c := range 3 {
				px[c] = uint8(min(255, int(px[c])+255-int(px[3])))
			}
		}
		px[3] = 255
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85})
	return out.Bytes(), err
}
