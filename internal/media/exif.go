package media

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"strings"
)

const (
	KometaOverlayTag = 0x04BC
	TCMOverlayTag    = 0x4242
)

// DetectImageExt sniffs the image file extension (including leading dot) from magic bytes.
// Returns "" if the data does not look like a supported image.
func DetectImageExt(data []byte) string {
	if len(data) < 4 {
		return ""
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return ".jpg"
	}
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return ".png"
	}
	if len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return ".webp"
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return ".gif"
	}
	if bytes.HasPrefix(data, []byte("BM")) {
		return ".bmp"
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	}
	return ""
}

// OverlayInfo reports whether an image contains Kometa or TitleCardMaker EXIF overlay tags.
type OverlayInfo struct {
	Kometa bool
	TCM    bool
}

// HasOverlayFile inspects an image file on disk for Kometa (0x04BC="overlay") and TCM (0x4242="titlecard") EXIF tags.
func HasOverlayFile(path string) (OverlayInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return OverlayInfo{}, err
	}
	return HasOverlayBytes(data), nil
}

// HasOverlayBytes inspects raw JPEG or PNG bytes for Kometa/TCM EXIF overlay tags.
func HasOverlayBytes(data []byte) OverlayInfo {
	var tiff []byte
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		tiff = extractJPEGExif(data)
	} else if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		tiff = extractPNGExif(data)
	}
	if len(tiff) < 8 {
		return OverlayInfo{}
	}
	return parseTIFFOverlayTags(tiff)
}

func extractJPEGExif(data []byte) []byte {
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			break
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xD9 || marker == 0xDA { // EOI or SOS
			break
		}
		if marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
			continue
		}
		if i+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			break
		}
		seg := data[i+2 : i+segLen]
		if marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return seg[6:]
		}
		i += segLen
	}
	return nil
}

func extractPNGExif(data []byte) []byte {
	i := 8
	for i+8 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[i : i+4]))
		chunkType := string(data[i+4 : i+8])
		i += 8
		if chunkLen < 0 || i+chunkLen+4 > len(data) {
			break
		}
		if chunkType == "eXIf" {
			return data[i : i+chunkLen]
		}
		i += chunkLen + 4 // data + CRC
	}
	return nil
}

func parseTIFFOverlayTags(tiff []byte) OverlayInfo {
	var bo binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return OverlayInfo{}
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return OverlayInfo{}
	}
	ifdOffset := int(bo.Uint32(tiff[4:8]))
	var info OverlayInfo
	walkIFD(tiff, bo, ifdOffset, &info, 0)
	return info
}

func walkIFD(tiff []byte, bo binary.ByteOrder, offset int, info *OverlayInfo, depth int) {
	if depth > 4 || offset < 0 || offset+2 > len(tiff) {
		return
	}
	count := int(bo.Uint16(tiff[offset : offset+2]))
	pos := offset + 2
	for i := 0; i < count; i++ {
		if pos+12 > len(tiff) {
			return
		}
		tag := bo.Uint16(tiff[pos : pos+2])
		typ := bo.Uint16(tiff[pos+2 : pos+4])
		num := int(bo.Uint32(tiff[pos+4 : pos+8]))
		valField := tiff[pos+8 : pos+12]
		pos += 12

		if tag == 0x8769 && typ == 4 && num == 1 { // ExifIFDPointer
			subOffset := int(bo.Uint32(valField))
			walkIFD(tiff, bo, subOffset, info, depth+1)
			continue
		}
		if tag != KometaOverlayTag && tag != TCMOverlayTag {
			continue
		}
		val := readASCIIOrBytes(tiff, bo, typ, num, valField)
		val = strings.TrimRight(val, "\x00")
		if tag == KometaOverlayTag && val == "overlay" {
			info.Kometa = true
		}
		if tag == TCMOverlayTag && val == "titlecard" {
			info.TCM = true
		}
	}
}

func readASCIIOrBytes(tiff []byte, bo binary.ByteOrder, typ uint16, num int, valField []byte) string {
	// type 2 = ASCII, type 1 = BYTE, type 7 = UNDEFINED
	if typ != 2 && typ != 1 && typ != 7 || num <= 0 {
		return ""
	}
	if num <= 4 {
		return string(valField[:num])
	}
	valOffset := int(bo.Uint32(valField))
	if valOffset < 0 || valOffset+num > len(tiff) {
		return ""
	}
	return string(tiff[valOffset : valOffset+num])
}
