//go:build !windows

package wechat

func resolveShortASCIIModelPaths(paths [4]string) [4]string {
	return paths
}

func needsASCIIModelPathFallback(_ [4]string) bool {
	return false
}

func stageASCIIFallbackModelPaths(paths [4]string) ([4]string, bool, error) {
	return paths, false, nil
}
