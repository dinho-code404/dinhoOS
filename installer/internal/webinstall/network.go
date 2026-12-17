package webinstall

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

// netInterfaces lists the live system's interfaces with addresses from the
// kernel (net.InterfaceAddrs) plus driver/wireless facts from /sys.
func netInterfaces() ([]Iface, error) {
	raw, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]Iface, 0, len(raw))
	for _, iface := range raw {
		info := Iface{
			Name:     iface.Name,
			MAC:      iface.HardwareAddr.String(),
			Loopback: iface.Flags&net.FlagLoopback != 0,
			Up:       iface.Flags&net.FlagUp != 0,
			IPv4:     []string{},
			IPv6:     []string{},
		}
		if link, err := os.Readlink(filepath.Join("/sys/class/net", iface.Name, "device/driver")); err == nil {
			info.Driver = filepath.Base(link)
		}
		if _, err := os.Stat(filepath.Join("/sys/class/net", iface.Name, "wireless")); err == nil {
			info.Wireless = true
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.String()
			if ipNet.IP.To4() != nil {
				info.IPv4 = append(info.IPv4, ipNet.String())
			} else if strings.Contains(ip, ":") {
				info.IPv6 = append(info.IPv6, ipNet.String())
			}
		}
		out = append(out, info)
	}
	return out, nil
}
