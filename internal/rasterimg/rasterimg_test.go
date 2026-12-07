package rasterimg

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func testImg(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	return img
}

func TestInspectPNG(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, testImg(300, 200)); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if info.MIME != "image/png" || info.Ext != ".png" || info.Width != 300 || info.Height != 200 {
		t.Fatalf("неверный результат: %+v", info)
	}
}

func TestInspectJPEGAndGIF(t *testing.T) {
	var j bytes.Buffer
	if err := jpeg.Encode(&j, testImg(120, 80), nil); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(j.Bytes())
	if err != nil || info.MIME != "image/jpeg" || info.Ext != ".jpg" || info.Width != 120 || info.Height != 80 {
		t.Fatalf("jpeg: %+v %v", info, err)
	}
	var g bytes.Buffer
	if err := gif.Encode(&g, testImg(50, 60), nil); err != nil {
		t.Fatal(err)
	}
	info, err = Inspect(g.Bytes())
	if err != nil || info.MIME != "image/gif" || info.Width != 50 || info.Height != 60 {
		t.Fatalf("gif: %+v %v", info, err)
	}
}

// jpegWithOrientation вставляет EXIF APP1 с тегом Orientation сразу после SOI.
func jpegWithOrientation(t *testing.T, base []byte, orient uint16, bigEndian bool) []byte {
	var bo binary.AppendByteOrder = binary.LittleEndian
	hdr := "II*\x00"
	if bigEndian {
		bo, hdr = binary.BigEndian, "MM\x00*"
	}
	tiff := []byte(hdr)
	tiff = bo.AppendUint32(tiff, 8)      // смещение IFD0
	tiff = bo.AppendUint16(tiff, 1)      // одна запись
	tiff = bo.AppendUint16(tiff, 0x0112) // Orientation
	tiff = bo.AppendUint16(tiff, 3)      // SHORT
	tiff = bo.AppendUint32(tiff, 1)
	tiff = bo.AppendUint16(tiff, orient)
	tiff = append(tiff, 0, 0)
	tiff = bo.AppendUint32(tiff, 0)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, base[2:]...)
}

func TestJPEGOrientationSwapsSides(t *testing.T) {
	var j bytes.Buffer
	if err := jpeg.Encode(&j, testImg(200, 100), nil); err != nil {
		t.Fatal(err)
	}
	for _, be := range []bool{false, true} {
		info, err := Inspect(jpegWithOrientation(t, j.Bytes(), 6, be))
		if err != nil || info.Width != 100 || info.Height != 200 {
			t.Fatalf("orientation 6 (be=%v): %+v %v", be, info, err)
		}
		info, err = Inspect(jpegWithOrientation(t, j.Bytes(), 1, be))
		if err != nil || info.Width != 200 || info.Height != 100 {
			t.Fatalf("orientation 1 (be=%v): %+v %v", be, info, err)
		}
	}
}

func TestInspectWebP(t *testing.T) {
	// VP8X: ширина-1 и высота-1 — 24-битные little-endian
	vp8x := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), 0, 0, 0, 0)
	vp8x = append(vp8x, 0x2b, 0x01, 0x00, 0xc7, 0x00, 0x00) // 300×200
	info, err := Inspect(vp8x)
	if err != nil || info.MIME != "image/webp" || info.Width != 300 || info.Height != 200 {
		t.Fatalf("vp8x: %+v %v", info, err)
	}
	// VP8L: 14 бит ширины-1 и 14 бит высоты-1
	v := uint32(99) | uint32(49)<<14 // 100×50
	vp8l := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x05\x00\x00\x00\x2f"), byte(v), byte(v>>8), byte(v>>16), byte(v>>24), 0, 0, 0)
	info, err = Inspect(vp8l)
	if err != nil || info.Width != 100 || info.Height != 50 {
		t.Fatalf("vp8l: %+v %v", info, err)
	}
	// VP8: стартовый код 9d 01 2a и 14-битные размеры
	vp8 := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 \x0a\x00\x00\x00\x00\x00\x00"), 0x9d, 0x01, 0x2a, 0x40, 0x01, 0xf0, 0x00) // 320×240
	info, err = Inspect(vp8)
	if err != nil || info.Width != 320 || info.Height != 240 {
		t.Fatalf("vp8: %+v %v", info, err)
	}
}

func TestInspectBMP(t *testing.T) {
	d := make([]byte, 54)
	copy(d, "BM")
	binary.LittleEndian.PutUint32(d[14:], 40)
	binary.LittleEndian.PutUint32(d[18:], 640)
	binary.LittleEndian.PutUint32(d[22:], uint32(0xFFFFFE20)) // -480: строки сверху вниз
	info, err := Inspect(d)
	if err != nil || info.MIME != "image/bmp" || info.Width != 640 || info.Height != 480 {
		t.Fatalf("bmp: %+v %v", info, err)
	}
}

func TestRejects(t *testing.T) {
	cases := map[string][]byte{
		"текст":         []byte("hello world, this is not an image"),
		"пусто":         {},
		"битый png":     []byte("\x89PNG\r\n\x1a\n\x00\x00"),
		"битый jpeg":    {0xFF, 0xD8, 0xFF, 0xE0, 0x00},
		"битый webp":    []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00"),
		"исполняемый":   []byte("MZ\x90\x00\x03\x00\x00\x00"),
		"html":          []byte("<html><script>alert(1)</script></html>"),
		"короткий bmp":  []byte("BM\x00\x00"),
		"gif без тела":  []byte("GIF89a"),
		"png заголовок": []byte("\x89PNG\r\n\x1a\n"),
	}
	for name, data := range cases {
		if _, err := Inspect(data); err == nil {
			t.Errorf("%s: ожидалась ошибка", name)
		} else if _, ok := err.(*Error); !ok {
			t.Errorf("%s: ошибка должна быть *Error, а не %T", name, err)
		}
	}
}

func TestTooLarge(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, testImg(10, 10)); err != nil {
		t.Fatal(err)
	}
	d := b.Bytes()
	binary.BigEndian.PutUint32(d[16:], 20000)                        // ширина в IHDR
	binary.BigEndian.PutUint32(d[29:], crc32.ChecksumIEEE(d[12:29])) // пересчитываем CRC чанка
	_, err := Inspect(d)
	if err == nil || !strings.Contains(err.Error(), "слишком большое") {
		t.Fatalf("ожидалась ошибка размера, получено %v", err)
	}
}

func TestMIMEByExt(t *testing.T) {
	for ext, want := range map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".bmp": "image/bmp"} {
		if got, ok := MIMEByExt(ext); !ok || got != want {
			t.Errorf("%s: %q %v", ext, got, ok)
		}
	}
	if _, ok := MIMEByExt(".exe"); ok {
		t.Error(".exe не должен поддерживаться")
	}
}
