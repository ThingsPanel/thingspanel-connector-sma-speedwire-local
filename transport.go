package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const multicastAddr = "239.12.255.254:9522"
const maxDatagram = 4096

type endpointConfig struct {
	ip                string
	susy              uint16
	serial            uint32
	usage             string
	timeout, interval time.Duration
}

func numeric(m map[string]any, k string, def, min, max int) (int, error) {
	raw, ok := m[k]
	if !ok || raw == nil || raw == "" {
		return def, nil
	}
	var n int
	switch x := raw.(type) {
	case float64:
		n = int(x)
		if float64(n) != x {
			return 0, errors.New("integer required")
		}
	case int:
		n = x
	case string:
		var e error
		n, e = strconv.Atoi(x)
		if e != nil {
			return 0, errors.New("integer required")
		}
	default:
		return 0, errors.New("integer required")
	}
	if n < min || n > max {
		return 0, errors.New("integer outside range")
	}
	return n, nil
}
func parseConfig(v map[string]any) (endpointConfig, error) {
	c := endpointConfig{usage: value(v, "usage")}
	ip := net.ParseIP(value(v, "source_ip"))
	if ip == nil || ip.To4() == nil {
		return c, errors.New("explicit source IPv4 required")
	}
	c.ip = ip.To4().String()
	if c.usage != "grid" && c.usage != "pv" {
		return c, errors.New("grid or pv usage required")
	}
	n, e := numeric(v, "susy_id", 0, 1, 65535)
	if e != nil || n == 0 {
		return c, errors.New("SUSy-ID required")
	}
	c.susy = uint16(n)
	n, e = numeric(v, "serial", 0, 1, 4294967295)
	if e != nil || n == 0 {
		return c, errors.New("serial required")
	}
	c.serial = uint32(n)
	t, e := numeric(v, "timeout_seconds", 10, 1, 60)
	if e != nil {
		return c, e
	}
	i, e := numeric(v, "interval_seconds", 5, 1, 3600)
	if e != nil {
		return c, e
	}
	c.timeout = time.Duration(t) * time.Second
	c.interval = time.Duration(i) * time.Second
	return c, nil
}
func parseCIDRs(raw string, managed bool) ([]*net.IPNet, error) {
	if strings.TrimSpace(raw) == "" {
		if managed {
			return nil, errors.New("SMA_SPEEDWIRE_ALLOWED_CIDRS required")
		}
		raw = "127.0.0.0/8"
	}
	var out []*net.IPNet
	for _, s := range strings.Split(raw, ",") {
		_, n, e := net.ParseCIDR(strings.TrimSpace(s))
		if e != nil {
			return nil, errors.New("invalid CIDR")
		}
		ones, bits := n.Mask.Size()
		if ones == 0 || bits != 32 {
			return nil, errors.New("IPv4 non-global CIDR only")
		}
		out = append(out, n)
	}
	return out, nil
}
func permitted(ip net.IP, allow []*net.IPNet) bool {
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, n := range allow {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

type sourceKey struct {
	ip     string
	susy   uint16
	serial uint32
}
type subscription struct {
	key  sourceKey
	data chan meterPacket
}
type seenTicker struct {
	value uint32
	at    time.Time
}
type receiver struct {
	conn  *net.UDPConn
	allow []*net.IPNet
	mu    sync.Mutex
	subs  map[*subscription]bool
	seen  map[sourceKey]seenTicker
	done  chan struct{}
}

func openReceiver(conn *net.UDPConn, allow []*net.IPNet) *receiver {
	r := &receiver{conn: conn, allow: allow, subs: map[*subscription]bool{}, seen: map[sourceKey]seenTicker{}, done: make(chan struct{})}
	go r.run()
	return r
}
func listenReceiver(ifname string, allow []*net.IPNet, managed bool) (*receiver, error) {
	if managed && strings.TrimSpace(ifname) == "" {
		return nil, errors.New("managed multicast interface required")
	}
	var iface *net.Interface
	var e error
	if ifname != "" {
		iface, e = net.InterfaceByName(ifname)
		if e != nil || iface.Flags&net.FlagUp == 0 {
			return nil, errors.New("invalid multicast interface")
		}
	}
	addr, e := net.ResolveUDPAddr("udp4", multicastAddr)
	if e != nil {
		return nil, e
	}
	conn, e := net.ListenMulticastUDP("udp4", iface, addr)
	if e != nil {
		return nil, e
	}
	return openReceiver(conn, allow), nil
}
func (r *receiver) close() {
	if r != nil {
		_ = r.conn.Close()
		<-r.done
	}
}
func (r *receiver) run() {
	defer close(r.done)
	b := make([]byte, maxDatagram+1)
	for {
		n, src, e := r.conn.ReadFromUDP(b)
		if e != nil {
			return
		}
		if n > maxDatagram || !permitted(src.IP, r.allow) {
			continue
		}
		p, e := parseMeter(b[:n])
		if e != nil {
			continue
		}
		key := sourceKey{src.IP.To4().String(), p.susy, p.serial}
		now := time.Now()
		r.mu.Lock()
		active := false
		for s := range r.subs {
			if s.key == key {
				active = true
				break
			}
		}
		if !active {
			r.mu.Unlock()
			continue
		}
		last, ok := r.seen[key]
		delta := p.ticker - last.value
		if ok && now.Sub(last.at) < 120*time.Second && (delta == 0 || delta >= 0x80000000) {
			r.mu.Unlock()
			continue
		}
		for k, t := range r.seen {
			if now.Sub(t.at) >= 120*time.Second {
				delete(r.seen, k)
			}
		}
		if len(r.seen) >= 256 && !ok {
			r.mu.Unlock()
			continue
		}
		r.seen[key] = seenTicker{p.ticker, now}
		p.observed = now.UTC()
		for s := range r.subs {
			if s.key == key {
				select {
				case s.data <- p:
				default:
				}
			}
		}
		r.mu.Unlock()
	}
}
func (r *receiver) collect(ctx context.Context, c endpointConfig, allow []*net.IPNet) (sample, error) {
	if r == nil || !permitted(net.ParseIP(c.ip), allow) {
		return sample{}, errors.New("SMA source unavailable or outside operator allowlist")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	s := &subscription{key: sourceKey{c.ip, c.susy, c.serial}, data: make(chan meterPacket, 1)}
	r.mu.Lock()
	if len(r.subs) >= 136 {
		r.mu.Unlock()
		return sample{}, errors.New("receiver capacity")
	}
	r.subs[s] = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.subs, s); r.mu.Unlock() }()
	select {
	case p := <-s.data:
		return mapSample(p, c.usage)
	case <-ctx.Done():
		return sample{}, ctx.Err()
	case <-r.done:
		return sample{}, fmt.Errorf("receiver closed")
	}
}
