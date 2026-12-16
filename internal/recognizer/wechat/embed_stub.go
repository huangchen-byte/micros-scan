//go:build !embed_bridge

package wechat

func embeddedBridgeLibrary() ([]byte, string) {
	return nil, ""
}
