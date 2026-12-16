//go:build embed_bridge && windows && amd64

package wechat

import _ "embed"

//go:embed prebuilt/windows_amd64/wechat_qrcode_bridge.dll
var prebuiltBridgeBytes []byte

func embeddedBridgeLibrary() ([]byte, string) {
	return prebuiltBridgeBytes, "wechat_qrcode_bridge.dll"
}
