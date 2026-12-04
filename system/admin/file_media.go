package admin

import (
	"bytes"
	"encoding/binary"
	"net/http"
)

const privateFileMediaPrefixSize = 64 << 10

func privateFileMediaKind(contentType string) string {
	if isInlineImage(contentType) {
		return "image"
	}
	switch contentType {
	case "video/mp4", "video/webm":
		return "video"
	case "audio/mpeg", "audio/wav":
		return "audio"
	default:
		return ""
	}
}

func detectPrivateFileMedia(data []byte) string {
	if len(data) > privateFileMediaPrefixSize {
		data = data[:privateFileMediaPrefixSize]
	}
	detected := http.DetectContentType(data)
	if isInlineImage(detected) || detected == "video/mp4" {
		return detected
	}
	if detected == "video/webm" && isPrivateWebM(data) {
		return "video/webm"
	}
	if detected == "audio/wave" && isPrivateWave(data) {
		return "audio/wav"
	}
	if isPrivateMP3(data) {
		return "audio/mpeg"
	}
	return ""
}

func isPrivateWebM(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("\x1a\x45\xdf\xa3")) {
		return false
	}
	size, width, ok := privateEBMLValue(data[4:], 8, false)
	if !ok || size > uint64(len(data)-4-width) {
		return false
	}
	data = data[4+width:][:int(size)]
	webm := false
	for len(data) > 0 {
		id, width, ok := privateEBMLValue(data, 4, true)
		if !ok {
			return false
		}
		data = data[width:]
		size, width, ok := privateEBMLValue(data, 8, false)
		if !ok || size > uint64(len(data)-width) {
			return false
		}
		data = data[width:]
		if id == 0x4282 {
			if webm || !bytes.Equal(data[:int(size)], []byte("webm")) {
				return false
			}
			webm = true
		}
		data = data[int(size):]
	}
	return webm
}

func privateEBMLValue(data []byte, maxWidth int, identifier bool) (uint64, int, bool) {
	if len(data) == 0 {
		return 0, 0, false
	}
	width, marker := 1, byte(0x80)
	for width <= maxWidth && data[0]&marker == 0 {
		width++
		marker >>= 1
	}
	if width > maxWidth || width > len(data) {
		return 0, 0, false
	}
	value := uint64(data[0])
	if !identifier {
		value &= uint64(marker - 1)
	}
	for _, b := range data[1:width] {
		value = value<<8 | uint64(b)
	}
	if !identifier && value == uint64(1)<<(7*width)-1 {
		return 0, 0, false
	}
	return value, width, true
}

func isPrivateMP3(data []byte) bool {
	if bytes.HasPrefix(data, []byte("ID3")) {
		if len(data) < 10 || data[3] < 2 || data[3] > 4 || data[4] == 0xff {
			return false
		}
		size := 0
		for _, b := range data[6:10] {
			if b&0x80 != 0 {
				return false
			}
			size = size<<7 | int(b)
		}
		offset := 10 + size
		if data[3] == 4 && data[5]&0x10 != 0 {
			offset += 10
		}
		if offset > len(data) {
			return false
		}
		data = data[offset:]
	}
	first := privateMP3FrameSize(data)
	if first == 0 || first > len(data)-4 {
		return false
	}
	second := privateMP3FrameSize(data[first:])
	return second > 0 && second <= len(data)-first &&
		data[1]&0x1e == data[first+1]&0x1e && data[2]&0x0c == data[first+2]&0x0c
}

func privateMP3FrameSize(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1]&0xe0 != 0xe0 || data[1]&6 != 2 {
		return 0
	}
	version, rate, bitrate := (data[1]>>3)&3, (data[2]>>2)&3, data[2]>>4
	if version == 1 || rate == 3 || bitrate == 0 || bitrate == 15 || data[3]&3 == 2 {
		return 0
	}
	rates := [...]int{44100, 48000, 32000}
	bitrates := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	sampleRate, coefficient := rates[rate], 144
	if version != 3 {
		bitrates = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		sampleRate /= 2
		coefficient = 72
		if version == 0 {
			sampleRate /= 2
		}
	}
	return coefficient*bitrates[bitrate]*1000/sampleRate + int((data[2]>>1)&1)
}

func isPrivateWave(data []byte) bool {
	if len(data) < 12 || binary.LittleEndian.Uint32(data[4:8]) < 36 {
		return false
	}
	data = data[12:]
	formatted := false
	for len(data) >= 8 {
		id, size := string(data[:4]), uint64(binary.LittleEndian.Uint32(data[4:8]))
		data = data[8:]
		if id == "data" {
			return formatted && size > 0 && len(data) > 0
		}
		if size > uint64(len(data)) {
			return false
		}
		if id == "fmt " {
			if size < 16 || binary.LittleEndian.Uint16(data[:2]) == 0 || binary.LittleEndian.Uint16(data[2:4]) == 0 || binary.LittleEndian.Uint32(data[4:8]) == 0 {
				return false
			}
			formatted = true
		}
		size += size % 2
		if size > uint64(len(data)) {
			return false
		}
		data = data[int(size):]
	}
	return false
}
