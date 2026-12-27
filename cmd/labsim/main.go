// Synthetic Speedwire meter-only fixture; sends only fixed local multicast
// measurement telegrams on disposable runner bridge, never queries devices.
package main

import (
	"encoding/binary"
	"encoding/json"
	"log"
	"net"
	"os"
	"syscall"
	"time"
)

func frame(susy uint16, serial, ticker uint32, plus, minus uint32, eplus, eminus uint64) []byte {
	payload := make([]byte, 12)
	binary.BigEndian.PutUint16(payload, 0x6069)
	binary.BigEndian.PutUint16(payload[2:], susy)
	binary.BigEndian.PutUint32(payload[4:], serial)
	binary.BigEndian.PutUint32(payload[8:], ticker)
	field := func(idx, typ byte, v uint64) {
		width := 4
		if typ == 8 {
			width = 8
		}
		entry := make([]byte, 4+width)
		binary.BigEndian.PutUint32(entry, uint32(1)<<24|uint32(idx)<<16|uint32(typ)<<8)
		if width == 4 {
			binary.BigEndian.PutUint32(entry[4:], uint32(v))
		} else {
			binary.BigEndian.PutUint64(entry[4:], v)
		}
		payload = append(payload, entry...)
	}
	field(1, 4, uint64(plus))
	field(2, 4, uint64(minus))
	field(1, 8, eplus)
	field(2, 8, eminus)
	field(31, 4, 0)
	field(32, 4, 230500)
	b := make([]byte, 16)
	copy(b, []byte{'S', 'M', 'A', 0})
	binary.BigEndian.PutUint16(b[4:], 4)
	binary.BigEndian.PutUint16(b[6:], 0x02a0)
	binary.BigEndian.PutUint32(b[8:], 1)
	binary.BigEndian.PutUint16(b[12:], uint16(len(payload)))
	binary.BigEndian.PutUint16(b[14:], 0x0010)
	return append(append(b, payload...), 0, 0, 0, 0)
}
func main() {
	path := os.Getenv("P046_LAB_STATE")
	if path == "" {
		log.Fatal("fixture state path required")
	}
	local := net.ParseIP("172.31.219.240").To4()
	if local == nil {
		log.Fatal("invalid lab IP")
	}
	dst := &net.UDPAddr{IP: net.ParseIP("239.12.255.254"), Port: 9522}
	c, e := net.DialUDP("udp4", &net.UDPAddr{IP: local}, dst)
	if e != nil {
		log.Fatal(e)
	}
	defer c.Close()
	raw, e := c.SyscallConn()
	if e != nil {
		log.Fatal(e)
	}
	var opt error
	if e := raw.Control(func(fd uintptr) {
		opt = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 1)
		if opt == nil {
			opt = syscall.SetsockoptInet4Addr(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, [4]byte{172, 31, 219, 240})
		}
	}); e != nil || opt != nil {
		log.Fatal("cannot scope fixture multicast")
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var tick uint32
	for range t.C {
		b, e := os.ReadFile(path)
		var f map[string]string
		if e != nil || json.Unmarshal(b, &f) != nil {
			continue
		}
		tick += 1000
		if f["phase"] == "baseline" {
			_, _ = c.Write(frame(270, 123456, tick, 1250, 2500, 12600000, 3600000))
			_, _ = c.Write(frame(349, 654321, tick, 2000, 5000, 7200000, 18000000))
		} else if f["phase"] == "recovery" {
			_, _ = c.Write(frame(270, 123456, tick, 0, 0, 13500000, 4500000))
			_, _ = c.Write(frame(349, 654321, tick, 0, 0, 8100000, 18900000))
		}
	}
}
