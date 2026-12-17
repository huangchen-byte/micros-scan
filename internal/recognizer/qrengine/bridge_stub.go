//go:build !native_engine

package qrengine

import (
	"errors"

	"micros-scan/internal/recognizer"
)

type nativeHandle = uintptr

var errNativeEngineDisabled = errors.New("二维码识别引擎未内置于当前构建")

func nativeCreate(_ *modelBuffers) (nativeHandle, error) {
	return 0, errNativeEngineDisabled
}

func nativeDestroy(_ nativeHandle) {}

func nativeDetectAndDecode(_ nativeHandle, _ []byte, _, _, _, _ int) ([]recognizer.QRResult, error) {
	return nil, errNativeEngineDisabled
}
