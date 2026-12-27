package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fixtureSusy = 270
const fixtureSerial = 123456

func fixtureFrame(susy uint16, serial, ticker uint32, plus, minus uint32) []byte {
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
		binary.BigEndian.PutUint32(entry, obis(idx, typ))
		if width == 4 {
			binary.BigEndian.PutUint32(entry[4:], uint32(v))
		} else {
			binary.BigEndian.PutUint64(entry[4:], v)
		}
		payload = append(payload, entry...)
	}
	field(1, 4, uint64(plus))
	field(2, 4, uint64(minus))
	field(1, 8, 12600000)
	field(2, 8, 3600000)
	field(21, 4, 1200)
	field(22, 4, 200)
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
func allowLoop(t *testing.T) []*net.IPNet {
	t.Helper()
	n, e := parseCIDRs("127.0.0.0/8", true)
	if e != nil {
		t.Fatal(e)
	}
	return n
}
func credentials(usage string) map[string]any {
	return map[string]any{"source_ip": "127.0.0.1", "susy_id": fixtureSusy, "serial": fixtureSerial, "usage": usage, "timeout_seconds": 1, "interval_seconds": 1}
}
func gateway(t *testing.T, fail *atomic.Bool) (*receiver, func()) {
	t.Helper()
	l, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	r := openReceiver(l, allowLoop(t))
	c, e := net.DialUDP("udp4", nil, l.LocalAddr().(*net.UDPAddr))
	if e != nil {
		r.close()
		t.Fatal(e)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTicker(15 * time.Millisecond)
		defer timer.Stop()
		var n uint32
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				n++
				if fail != nil && fail.Load() {
					continue
				}
				_, _ = c.Write(fixtureFrame(fixtureSusy, 999, n, 9999, 0)) // not configured
				_, _ = c.Write(fixtureFrame(fixtureSusy, fixtureSerial, n, 1250, 2500))
			}
		}
	}()
	return r, func() { close(stop); <-done; c.Close(); r.close() }
}
func TestProtocol(t *testing.T) {
	f := fixtureFrame(fixtureSusy, fixtureSerial, 100, 1250, 2500)
	p, e := parseMeter(f)
	if e != nil {
		t.Fatal(e)
	}
	s, e := mapSample(p, "grid")
	if e != nil || s.remoteID != meterID(fixtureSusy, fixtureSerial) {
		t.Fatal(s, e)
	}
	for k, v := range map[string]float64{"power_w": -125, "power_import_w": 125, "power_export_w": 250, "energy_import_kwh": 3.5, "energy_export_kwh": 1, "power_l1_w": 100, "current_l1_a": 0, "voltage_l1_v": 230.5} {
		if s.values[k] != v {
			t.Fatalf("%s=%v want %v", k, s.values[k], v)
		}
	}
	pv, e := mapSample(p, "pv")
	if e != nil || pv.values["power_w"] != float64(125) {
		t.Fatal("PV orientation")
	}
	for _, bad := range [][]byte{f[:10], f[:len(f)-1], append(append([]byte{}, f...), 1), make([]byte, maxDatagram+1)} {
		if _, e := parseMeter(bad); e == nil {
			t.Fatal("invalid frame accepted")
		}
	}
	wrong := append([]byte{}, f...)
	wrong[16] = 0x60
	wrong[17] = 0x65
	if _, e := parseMeter(wrong); e == nil {
		t.Fatal("inverter/other protocol accepted")
	}
	p.fields = map[uint32]uint64{obis(1, 4): 0}
	if _, e := mapSample(p, "grid"); e == nil {
		t.Fatal("missing minus fabricated zero")
	}
}
func TestActualUDP(t *testing.T) {
	r, close := gateway(t, nil)
	defer close()
	cfg, e := parseConfig(credentials("grid"))
	if e != nil {
		t.Fatal(e)
	}
	s, e := r.collect(context.Background(), cfg, allowLoop(t))
	if e != nil || s.remoteID != meterID(fixtureSusy, fixtureSerial) || s.values["power_w"] != float64(-125) {
		t.Fatal(s, e)
	}
	if _, e := r.collect(context.Background(), cfg, nil); e == nil {
		t.Fatal("unauthorized source")
	}
	cfg.serial = 888
	if _, e := r.collect(context.Background(), cfg, allowLoop(t)); e == nil {
		t.Fatal("unrelated sender published")
	}
}
func TestTickerDuplicateAndWrap(t *testing.T) {
	l, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	r := openReceiver(l, allowLoop(t))
	defer r.close()
	c, e := net.DialUDP("udp4", nil, l.LocalAddr().(*net.UDPAddr))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	cfg, _ := parseConfig(credentials("grid"))
	send := func(tickers ...uint32) {
		go func() {
			time.Sleep(35 * time.Millisecond)
			for _, tick := range tickers {
				_, _ = c.Write(fixtureFrame(fixtureSusy, fixtureSerial, tick, 1250, 2500))
				time.Sleep(15 * time.Millisecond)
			}
		}()
	}
	send(0xfffffff0)
	p, e := r.collect(context.Background(), cfg, allowLoop(t))
	if e != nil || p.values["meter_ticker_ms"] != uint32(0xfffffff0) {
		t.Fatal("first ticker")
	}
	send(0xfffffff0, 0xffffffef, 5)
	p, e = r.collect(context.Background(), cfg, allowLoop(t))
	if e != nil || p.values["meter_ticker_ms"] != uint32(5) {
		t.Fatal("duplicate/out-of-order or wrap failed")
	}
}
func TestSDKDiscovery(t *testing.T) {
	recv, close := gateway(t, nil)
	defer close()
	h := newHandler(sdk.ConnectorInfo{}, allowLoop(t))
	h.receiver = recv
	defer h.clearBindings()
	voucher := marshal(credentials("grid"))
	d, e := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: voucher, Page: 1})
	if e != nil || len(d.List) != 1 {
		t.Fatal(e)
	}
	device := d.List[0]
	pc := parseMap(device.ProtocolConfig)
	if value(pc, "remote_id") != device.DeviceNumber || value(pc, "device_number") != device.DeviceNumber {
		t.Fatal("discovery identity error")
	}
	s := httptest.NewServer(sdk.NewServer(sdk.ConnectorInfo{ServiceIdentifier: "sma-speedwire-local", InstanceID: "test"}, h))
	defer s.Close()
	for path, needle := range map[string]string{"/health": "ok", "/api/v1/form/config": "susy_id", "/api/v1/plugin/device/list?voucher=" + url.QueryEscape(voucher) + "&page=1": device.DeviceNumber} {
		resp, e := http.Get(s.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), needle) {
			t.Fatal("SDK response")
		}
	}
	cmd, e := http.Post(s.URL+"/api/v1/device/command", "application/json", strings.NewReader(`{"device_id":"test","command":{"set":1}}`))
	if e != nil {
		t.Fatal(e)
	}
	defer cmd.Body.Close()
	if cmd.StatusCode < 300 {
		t.Fatal("control accepted")
	}
}
func TestMockLifecycle(t *testing.T) {
	var fail atomic.Bool
	recv, close := gateway(t, &fail)
	defer close()
	cfg := credentials("grid")
	remote := meterID(fixtureSusy, fixtureSerial)
	var present atomic.Bool
	present.Store(true)
	var token atomic.Value
	token.Store("token1")
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer runtime" || r.URL.Path != "/api/v1/plugin/service/access/list" {
			w.WriteHeader(403)
			return
		}
		var devs []map[string]any
		if present.Load() {
			devs = append(devs, map[string]any{"id": "platform-a", "device_number": "svc-namespaced", "voucher": map[string]any{"username": token.Load()}, "protocol_config": map[string]any{"remote_id": remote, "device_number": remote, "source_ip": "169.254.169.254"}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"voucher": cfg, "devices": devs}}})
	}))
	defer mock.Close()
	info := sdk.ConnectorInfo{ServiceIdentifier: "sma-speedwire-local", RuntimeToken: "runtime", BackendURL: mock.URL}
	h := newHandler(info, allowLoop(t))
	h.receiver = recv
	defer h.clearBindings()
	events := make(chan string, 30)
	h.sink = func(id, key string, s *sample) error {
		if id != "platform-a" {
			return fmt.Errorf("wrong id")
		}
		events <- fmt.Sprintf("%s:%t", key, s != nil)
		return nil
	}
	client := sdk.NewPlatformClient(info, nil)
	apply := func() {
		t.Helper()
		if e := reconcileOnce(context.Background(), client, h); e != nil {
			t.Fatal(e)
		}
	}
	wait := func(want string) {
		t.Helper()
		deadline := time.After(9 * time.Second)
		for {
			select {
			case got := <-events:
				if got == want {
					return
				}
			case <-deadline:
				t.Fatal("missing", want)
			}
		}
	}
	apply()
	wait("token1:true")
	b, _ := h.snapshot()
	if value(b["platform-a"], "device_number") != remote {
		t.Fatal("external number lost")
	}
	fail.Store(true)
	wait("token1:false")
	fail.Store(false)
	wait("token1:true")
	token.Store("token2")
	apply()
	wait("token2:true")
	present.Store(false)
	apply()
	b, _ = h.snapshot()
	if len(b) != 0 {
		t.Fatal("unbind failed")
	}
}
