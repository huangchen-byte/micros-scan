//go:build native_engine

package qrengine

/*
#cgo CFLAGS: -I../../../native/qr_engine
#include "engine.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"micros-scan/internal/recognizer"
)

type nativeHandle = *C.QREHandle

func nativeCreate(bufs *modelBuffers) (nativeHandle, error) {
	if bufs == nil {
		return nil, errors.New("engine model buffers are empty")
	}
	var errBuf [1024]C.char
	h := C.qre_create_from_memory(
		(*C.uint8_t)(unsafe.Pointer(&bufs.detCfg[0])),
		C.size_t(len(bufs.detCfg)),
		(*C.uint8_t)(unsafe.Pointer(&bufs.detWeights[0])),
		C.size_t(len(bufs.detWeights)),
		(*C.uint8_t)(unsafe.Pointer(&bufs.srCfg[0])),
		C.size_t(len(bufs.srCfg)),
		(*C.uint8_t)(unsafe.Pointer(&bufs.srWeights[0])),
		C.size_t(len(bufs.srWeights)),
		&errBuf[0],
		C.int32_t(len(errBuf)),
	)
	runtime.KeepAlive(bufs)
	if h == nil {
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "native engine create returned null handle"
		}
		return nil, errors.New(msg)
	}
	return h, nil
}

func nativeDestroy(h nativeHandle) {
	if h != nil {
		C.qre_destroy(h)
	}
}

func nativeDetectAndDecode(h nativeHandle, data []byte, width, height, stride, channels int) ([]recognizer.QRResult, error) {
	var outList C.QREResultList
	var errBuf [1024]C.char

	rc := C.qre_detect_and_decode(
		h,
		(*C.uint8_t)(unsafe.Pointer(&data[0])),
		C.int32_t(width),
		C.int32_t(height),
		C.int32_t(stride),
		C.int32_t(channels),
		&outList,
		&errBuf[0],
		C.int32_t(len(errBuf)),
	)
	runtime.KeepAlive(data)

	if rc != 0 {
		C.qre_free_result(&outList)
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = fmt.Sprintf("native error code %d", int(rc))
		}
		return nil, errors.New(msg)
	}
	defer C.qre_free_result(&outList)

	if outList.count <= 0 || outList.items == nil {
		return nil, nil
	}

	items := unsafe.Slice(outList.items, int(outList.count))
	results := make([]recognizer.QRResult, 0, len(items))
	for _, it := range items {
		if it.text == nil {
			continue
		}
		text := C.GoString(it.text)
		if text == "" {
			continue
		}
		var pts [][2]float32
		if it.has_points != 0 {
			pts = [][2]float32{
				{float32(it.points[0]), float32(it.points[1])},
				{float32(it.points[2]), float32(it.points[3])},
				{float32(it.points[4]), float32(it.points[5])},
				{float32(it.points[6]), float32(it.points[7])},
			}
		}
		results = append(results, recognizer.QRResult{
			Text:   text,
			Points: pts,
		})
	}
	return results, nil
}
