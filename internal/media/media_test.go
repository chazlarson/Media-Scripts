package media

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"testing"
)

func buildTestJPEGWithExifTag(tag uint16, value string) []byte {
	valBytes := append([]byte(value), 0)
	// Build little-endian TIFF header + 1 IFD entry + value
	var tiff bytes.Buffer
	tiff.WriteString("II")
	binary.Write(&tiff, binary.LittleEndian, uint16(42))
	binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset

	// IFD0: 1 entry
	binary.Write(&tiff, binary.LittleEndian, uint16(1))
	binary.Write(&tiff, binary.LittleEndian, tag)
	binary.Write(&tiff, binary.LittleEndian, uint16(2)) // ASCII
	binary.Write(&tiff, binary.LittleEndian, uint32(len(valBytes)))
	valOffset := uint32(8 + 2 + 12 + 4)
	binary.Write(&tiff, binary.LittleEndian, valOffset)
	binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD
	tiff.Write(valBytes)

	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8}) // SOI
	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	jpeg.Write([]byte{0xFF, 0xE1}) // APP1
	binary.Write(&jpeg, binary.BigEndian, uint16(len(payload)+2))
	jpeg.Write(payload)
	jpeg.Write([]byte{0xFF, 0xD9}) // EOI
	return jpeg.Bytes()
}

func TestHasOverlayBytes(t *testing.T) {
	kometaJPEG := buildTestJPEGWithExifTag(KometaOverlayTag, "overlay")
	info := HasOverlayBytes(kometaJPEG)
	if !info.Kometa || info.TCM {
		t.Fatalf("expected Kometa=true TCM=false, got %+v", info)
	}

	tcmJPEG := buildTestJPEGWithExifTag(TCMOverlayTag, "titlecard")
	info2 := HasOverlayBytes(tcmJPEG)
	if info2.Kometa || !info2.TCM {
		t.Fatalf("expected Kometa=false TCM=true, got %+v", info2)
	}
}

func TestAssetTargetPath(t *testing.T) {
	opts := AssetPathOptions{
		AssetDir:        "assets",
		LibraryName:     "TV Shows",
		AssetsByLibrary: true,
		UseAssetFolders: true,
	}
	got := AssetTargetPath(opts, "episode", "Breaking Bad (2008)", "poster", 1, 3, ".jpg")
	want := filepath.Join("assets", "TV Shows", "Breaking Bad (2008)", "S01E03.jpg")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	if LetterDir("The Matrix (1999)") != "M" {
		t.Errorf("expected M for The Matrix")
	}
	if LetterDir("1917 (2019)") != "1" {
		t.Errorf("expected 1 for 1917")
	}
}
