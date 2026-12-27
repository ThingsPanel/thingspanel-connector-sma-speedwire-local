package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/eclipse/paho.mqtt.golang/packets"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net"
	"testing"
	"time"
)

// TCP protocol fixture for cloud systems without Mosquitto. A real Paho client
// establishes MQTT CONNECT and emits actual QoS1 frames, not an injected sink.
func TestActualMQTTWireFixture(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	result := make(chan error, 1)
	go func() {
		var err error
		defer func() { result <- err }()
		c, e := l.Accept()
		if e != nil {
			err = e
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(8 * time.Second))
		p, e := packets.ReadPacket(c)
		if e != nil {
			err = e
			return
		}
		connect, ok := p.(*packets.ConnectPacket)
		if !ok || connect.Username != "wire-device-token" {
			err = fmt.Errorf("per-device CONNECT credential mismatch")
			return
		}
		if e := packets.NewControlPacket(packets.Connack).Write(c); e != nil {
			err = e
			return
		}
		seen := map[string]bool{}
		for len(seen) < 2 {
			p, e := packets.ReadPacket(c)
			if e != nil {
				err = e
				return
			}
			pub, ok := p.(*packets.PublishPacket)
			if !ok || pub.Qos != 1 {
				err = fmt.Errorf("expected QoS1 publish")
				return
			}
			switch pub.TopicName {
			case "devices/telemetry":
				var d map[string]any
				if json.Unmarshal(pub.Payload, &d) != nil || d["power_w"] != float64(-125) || d["current_l1_a"] != float64(0) || d["energy_import_kwh"] != 3.5 || d["observed_at"] == nil {
					err = fmt.Errorf("actual wire payload mismatch")
					return
				}
				seen["telemetry"] = true
			case "devices/status/fixture-wire":
				if string(pub.Payload) != "1" {
					err = fmt.Errorf("online wire mismatch")
					return
				}
				seen["status"] = true
			default:
				err = fmt.Errorf("unexpected topic")
				return
			}
			ack := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
			ack.MessageID = pub.MessageID
			if e = ack.Write(c); e != nil {
				err = e
				return
			}
		}
	}()
	recv, close := gateway(t, nil)
	defer close()
	cfg := credentials("grid")
	cfg["remote_id"] = meterID(fixtureSusy, fixtureSerial)
	cfg["device_number"] = cfg["remote_id"]
	h := newHandler(sdk.ConnectorInfo{MQTTBroker: "tcp://" + l.Addr().String(), InstanceID: "wire-fixture"}, allowLoop(t))
	h.receiver = recv
	defer h.clearBindings()
	if e = h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: "fixture-wire", AccessToken: "wire-device-token", DeviceConfig: cfg}); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("MQTT wire deadline")
	}
}
