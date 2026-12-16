//go:build embed_bridge && linux && arm64

package wechat

import _ "embed"

//go:embed prebuilt/linux_arm64/libwechat_qrcode_bridge.so
var prebuiltBridgeBytes []byte

func embeddedBridgeLibrary() ([]byte, string) {
	return prebuiltBridgeBytes, "libwechat_qrcode_bridge.so"
}
