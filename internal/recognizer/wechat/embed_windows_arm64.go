//go:build embed_bridge && windows && arm64

package wechat

import _ "embed"

//go:embed prebuilt/windows_arm64/wechat_qrcode_bridge.dll
var prebuiltBridgeBytes []byte

func embeddedBridgeLibrary() ([]byte, string) {
	return prebuiltBridgeBytes, "wechat_qrcode_bridge.dll"
}
