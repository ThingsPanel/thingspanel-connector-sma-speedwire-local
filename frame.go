package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

type sample struct {
	remoteID string
	observed time.Time
	values   map[string]any
}
type meterPacket struct {
	susy           uint16
	serial, ticker uint32
	fields         map[uint32]uint64
	observed       time.Time
}

func meterID(susy uint16, serial uint32) string {
	var data [6]byte
	binary.BigEndian.PutUint16(data[:2], susy)
	binary.BigEndian.PutUint32(data[2:], serial)
	h := sha256.Sum256(data[:])
	return "sma-" + hex.EncodeToString(h[:16])
}
func parseMeter(b []byte) (meterPacket, error) {
	p := meterPacket{fields: map[uint32]uint64{}}
	errBad := errors.New("invalid Speedwire meter datagram")
	if len(b) < 32 || len(b) > maxDatagram || !bytes.Equal(b[:4], []byte{'S', 'M', 'A', 0}) || binary.BigEndian.Uint16(b[4:6]) != 4 || binary.BigEndian.Uint16(b[6:8]) != 0x02a0 || binary.BigEndian.Uint32(b[8:12]) != 1 || binary.BigEndian.Uint16(b[14:16]) != 0x0010 {
		return p, errBad
	}
	n := int(binary.BigEndian.Uint16(b[12:14]))
	if n < 12 || 16+n+4 != len(b) || !bytes.Equal(b[16+n:], []byte{0, 0, 0, 0}) || binary.BigEndian.Uint16(b[16:18]) != 0x6069 {
		return p, errBad
	}
	p.susy = binary.BigEndian.Uint16(b[18:20])
	p.serial = binary.BigEndian.Uint32(b[20:24])
	p.ticker = binary.BigEndian.Uint32(b[24:28])
	if p.susy == 0 || p.serial == 0 {
		return p, errBad
	}
	for i := 28; i < 16+n; {
		if 16+n-i < 8 {
			return p, errBad
		}
		code := binary.BigEndian.Uint32(b[i : i+4])
		ch, idx, typ, tariff := b[i], b[i+1], b[i+2], b[i+3]
		if _, ok := p.fields[code]; ok {
			return p, errBad
		}
		vendor := (ch >= 128 && ch <= 199) || (idx >= 128 && idx <= 199) || idx == 240 || typ >= 128 || tariff >= 128
		width := 4
		if !vendor && typ == 8 {
			width = 8
		} else if !vendor && typ != 4 {
			return p, errBad
		}
		if 16+n-i < 4+width {
			return p, errBad
		}
		var v uint64
		if width == 8 {
			v = binary.BigEndian.Uint64(b[i+4 : i+12])
		} else {
			v = uint64(binary.BigEndian.Uint32(b[i+4 : i+8]))
		}
		p.fields[code] = v
		i += 4 + width
		if len(p.fields) > 256 {
			return p, errBad
		}
	}
	return p, nil
}
func obis(index, typ byte) uint32 { return uint32(1)<<24 | uint32(index)<<16 | uint32(typ)<<8 }
func mapSample(p meterPacket, usage string) (sample, error) {
	out := map[string]any{}
	errBad := errors.New("missing required SMA power pair")
	get := func(idx, typ byte) (float64, bool) { v, ok := p.fields[obis(idx, typ)]; return float64(v), ok }
	plus, a := get(1, 4)
	minus, b := get(2, 4)
	if !a || !b {
		return sample{}, errBad
	}
	out["power_import_w"] = plus / 10
	out["power_export_w"] = minus / 10
	net := (plus - minus) / 10
	if usage == "pv" {
		net = -net
	}
	out["power_w"] = net
	if e1, a := get(1, 8); a {
		if e2, b := get(2, 8); b {
			out["energy_import_kwh"] = e1 / 3600000
			out["energy_export_kwh"] = e2 / 3600000
		}
	}
	for i, off := range []byte{20, 40, 60} {
		if x, a := get(off+1, 4); a {
			if y, b := get(off+2, 4); b {
				v := (x - y) / 10
				if usage == "pv" {
					v = -v
				}
				out[fmt.Sprintf("power_l%d_w", i+1)] = v
			}
		}
		if v, ok := get(off+11, 4); ok {
			out[fmt.Sprintf("current_l%d_a", i+1)] = v / 1000
		}
		if v, ok := get(off+12, 4); ok {
			out[fmt.Sprintf("voltage_l%d_v", i+1)] = v / 1000
		}
	}
	out["meter_ticker_ms"] = p.ticker
	return sample{remoteID: meterID(p.susy, p.serial), observed: p.observed, values: out}, nil
}
