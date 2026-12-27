package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func TestLocalMQTTWire(t *testing.T) {
	bin, e := exec.LookPath("mosquitto")
	if e != nil {
		t.Skip("mosquitto not available")
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf := filepath.Join(t.TempDir(), "broker.conf")
	e = os.WriteFile(conf, []byte(fmt.Sprintf("listener %d 127.0.0.1\nallow_anonymous true\npersistence false\n", port)), 0600)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-c", conf)
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, e := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if e == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("isolated broker startup")
		}
		time.Sleep(25 * time.Millisecond)
	}
	broker := "tcp://" + addr
	sub := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(broker).SetClientID("tp819-sma-test").SetAutoReconnect(false))
	ct := sub.Connect()
	if !ct.WaitTimeout(3*time.Second) || ct.Error() != nil {
		t.Fatal("subscriber connection")
	}
	defer sub.Disconnect(100)
	got := make(chan string, 16)
	st := sub.Subscribe("devices/#", 1, func(_ mqtt.Client, m mqtt.Message) { got <- m.Topic() + " " + string(m.Payload()) })
	if !st.WaitTimeout(3*time.Second) || st.Error() != nil {
		t.Fatal("subscriber setup")
	}
	recv, close := gateway(t, nil)
	defer close()
	cfg := credentials("grid")
	cfg["remote_id"] = meterID(fixtureSusy, fixtureSerial)
	h := newHandler(sdk.ConnectorInfo{MQTTBroker: broker, InstanceID: "local-sma"}, allowLoop(t))
	h.receiver = recv
	defer h.clearBindings()
	if e = h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: "fixture-sma", AccessToken: "synthetic-token", DeviceConfig: cfg}); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case message := <-got:
			if strings.HasPrefix(message, "devices/telemetry ") && strings.Contains(message, `"power_w":-125`) && strings.Contains(message, `"energy_import_kwh":3.5`) && strings.Contains(message, `"observed_at"`) {
				seen["telemetry"] = true
			}
			if message == "devices/status/fixture-sma 1" {
				seen["online"] = true
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("missing MQTT payload/status: %v", seen)
		}
	}
}
