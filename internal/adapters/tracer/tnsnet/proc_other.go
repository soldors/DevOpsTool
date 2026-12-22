//go:build !windows

package tnsnet

func lookupProcess(localIP string, localPort uint16, remoteIP string, remotePort uint16) (uint32, string) {
	return 0, ""
}
