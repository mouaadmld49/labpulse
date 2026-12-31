package collector

import (
	"encoding/binary"
	"strings"

	"labpulse/internal/protocol"
)

// parseSMBIOS reads the table that the firmware gives to every system: mother
// board, processors and memory modules. It must accept any broken table.
func parseSMBIOS(data []byte) []protocol.Component {
	var out []protocol.Component
	for len(data) >= 4 {
		kind, length := data[0], int(data[1])
		if length < 4 || length > len(data) {
			break
		}
		body := data[:length]
		// The strings follow: each ends with a zero, and an empty one ends the list.
		rest := data[length:]
		end := strings.Index(string(rest), "\x00\x00")
		if end < 0 {
			break
		}
		texts := strings.Split(string(rest[:end]), "\x00")
		data = rest[end+2:]

		text := func(offset int) string {
			if offset >= length || body[offset] == 0 || int(body[offset]) > len(texts) {
				return ""
			}
			return known(texts[body[offset]-1])
		}
		switch kind {
		case 2: // mother board
			out = append(out, component("board", text(4)+" "+text(5), text(7), 0))
		case 4: // processor
			if length > 0x18 && body[0x18]&0x40 == 0 { // empty socket
				continue
			}
			out = append(out, component("cpu", text(0x10), "", 0))
		case 17: // memory module
			if bytes := memoryBytes(body); bytes > 0 {
				out = append(out, component("memory", text(0x17)+" "+text(0x1a), text(0x18), bytes))
			}
		case 127: // end of table
			return out
		}
	}
	return out
}

func memoryBytes(body []byte) int64 {
	if len(body) < 0x0e {
		return 0
	}
	size := int64(binary.LittleEndian.Uint16(body[0x0c:]))
	switch {
	case size == 0 || size == 0xffff: // empty slot, or unknown
		return 0
	case size == 0x7fff && len(body) >= 0x20: // 32 GB or more
		return int64(binary.LittleEndian.Uint32(body[0x1c:])&0x7fffffff) << 20
	case size&0x8000 != 0:
		return (size & 0x7fff) << 10
	default:
		return size << 20
	}
}
