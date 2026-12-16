package wechat

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

var errBridgeNotFound = errors.New("wechat_qrcode bridge library not found")

type bridgeAPI struct {
	handle          uintptr
	libPath         string
	create          func(detectProto, detectModel, srProto, srModel string, errBuf *byte, errLen int32) uintptr
	detectAndDecode func(handle uintptr, data *uint8, width, height, stride, channels int32, outList *wqrResultList, errBuf *byte, errLen int32) int32
	freeResult      func(outList *wqrResultList)
	destroy         func(handle uintptr)
}

// wqrItem mirrors C struct WQRItem in native/wechat_qrcode_bridge/bridge.h (48 bytes on 64-bit).
type wqrItem struct {
	text      uintptr
	points    [8]float32
	hasPoints int32
	_pad      int32
}

// wqrResultList mirrors C struct WQRResultList in native/wechat_qrcode_bridge/bridge.h (16 bytes on 64-bit).
type wqrResultList struct {
	items uintptr
	count int32
	_pad  int32
}

func defaultBridgeFilename() string {
	if runtime.GOOS == "windows" {
		return "wechat_qrcode_bridge.dll"
	}
	return "libwechat_qrcode_bridge.so"
}

func resolveBridgePath(configuredPath, cacheDir string) (string, error) {
	if p := strings.TrimSpace(configuredPath); p != "" {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("配置的桥接库路径无效 (%s): %w", p, err)
		}
		return p, nil
	}

	if envPath := strings.TrimSpace(os.Getenv("MICROS_SCAN_BRIDGE_LIB")); envPath != "" {
		if _, err := os.Stat(envPath); err != nil {
			return "", fmt.Errorf("环境变量 MICROS_SCAN_BRIDGE_LIB 路径无效 (%s): %w", envPath, err)
		}
		return envPath, nil
	}

	libName := defaultBridgeFilename()
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), libName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	if embeddedBytes, embeddedName := embeddedBridgeLibrary(); len(embeddedBytes) > 0 && embeddedName != "" {
		path, err := ensureExtractedBridge(embeddedBytes, embeddedName, cacheDir)
		if err != nil {
			return "", err
		}
		return path, nil
	}

	return "", fmt.Errorf("%w: 请将 %s 置于程序同级目录或配置 qrcode.bridge_lib_path", errBridgeNotFound, libName)
}

func defaultExeDir() string {
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		tmp := os.TempDir()
		if resolvedTmp, terr := filepath.EvalSymlinks(tmp); terr == nil {
			tmp = resolvedTmp
		}
		if rel, rerr := filepath.Rel(filepath.Clean(tmp), filepath.Clean(exeDir)); rerr == nil {
			check := rel
			if runtime.GOOS == "windows" {
				check = strings.ToLower(check)
			}
			if check != "." && check != ".." && !strings.HasPrefix(check, ".."+string(filepath.Separator)) {
				return exeDir
			}
		} else {
			return exeDir
		}
	}
	if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		return wd
	}
	return "."
}

func ensureExtractedBridge(data []byte, fileName, cacheDir string) (string, error) {
	sum := sha256.Sum256(data)
	tag := hex.EncodeToString(sum[:8])
	base := strings.TrimSpace(cacheDir)
	if base == "" {
		base = filepath.Join(defaultExeDir(), "native")
	}
	targetDir := filepath.Join(base, tag)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create native cache dir %s: %w", targetDir, err)
	}
	dest := filepath.Join(targetDir, fileName)
	if info, err := os.Stat(dest); err == nil && info.Size() == int64(len(data)) {
		existing, rerr := os.ReadFile(dest)
		if rerr == nil && sha256.Sum256(existing) == sum {
			return dest, nil
		}
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		return "", fmt.Errorf("write embedded bridge %s: %w", dest, err)
	}
	return dest, nil
}

func loadBridge(configuredPath, cacheDir string) (*bridgeAPI, error) {
	libPath, err := resolveBridgePath(configuredPath, cacheDir)
	if err != nil {
		return nil, err
	}
	handle, err := openSharedLibrary(libPath)
	if err != nil {
		return nil, fmt.Errorf("加载桥接库失败 (%s): %w", libPath, err)
	}

	api := &bridgeAPI{
		handle:  handle,
		libPath: libPath,
	}
	if err := registerSymbols(api); err != nil {
		_ = closeSharedLibrary(handle)
		return nil, err
	}
	return api, nil
}

func registerSymbols(api *bridgeAPI) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("绑定桥接库导出符号失败 (%s): %v", api.libPath, r)
		}
	}()
	purego.RegisterLibFunc(&api.create, api.handle, "wqr_create")
	purego.RegisterLibFunc(&api.detectAndDecode, api.handle, "wqr_detect_and_decode")
	purego.RegisterLibFunc(&api.freeResult, api.handle, "wqr_free_result")
	purego.RegisterLibFunc(&api.destroy, api.handle, "wqr_destroy")
	return nil
}

func (a *bridgeAPI) close() {
	if a != nil && a.handle != 0 {
		_ = closeSharedLibrary(a.handle)
		a.handle = 0
	}
}

func ptrToUnsafe(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func cStringToGo(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	const maxLen = 1 << 20
	base := ptrToUnsafe(ptr)
	buf := unsafe.Slice((*byte)(base), maxLen)
	n := 0
	for n < maxLen && buf[n] != 0 {
		n++
	}
	return string(buf[:n])
}

func cErrToGo(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}
