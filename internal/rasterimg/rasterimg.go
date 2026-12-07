// Package rasterimg определяет формат и размеры растровых изображений плана
// (PNG, JPEG, GIF, WebP, BMP) по содержимому файла, а не по расширению.
// Файл целиком не декодируется: читаются только заголовки, поэтому «бомбы
// распаковки» не страшны; размеры дополнительно ограничены MaxSide.
package rasterimg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"  // регистрирует декодер GIF для image.DecodeConfig
	_ "image/jpeg" // регистрирует декодер JPEG
	_ "image/png"  // регистрирует декодер PNG
)

// MaxSide — максимальная длина стороны изображения в пикселях.
const MaxSide = 16384

// Info — результат разбора.
type Info struct {
	MIME   string  // например, image/png
	Ext    string  // расширение с точкой, например .png
	Width  float64 // размеры с учётом EXIF-ориентации (как их покажет браузер)
	Height float64
}

// Error — ошибка, текст которой можно показать администратору.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func fail(msg string) error { return &Error{Msg: msg} }

var mimeByExt = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
}

// MIMEByExt возвращает Content-Type для сохранённого файла плана по его расширению.
func MIMEByExt(ext string) (string, bool) {
	m, ok := mimeByExt[ext]
	return m, ok
}

// Inspect определяет формат и размеры. Возвращает *Error, если формат не
// поддерживается или файл повреждён.
func Inspect(data []byte) (*Info, error) {
	var (
		info Info
		w, h int
		err  error
	)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		info.MIME, info.Ext = "image/png", ".png"
		w, h, err = decodeConfig(data)
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		info.MIME, info.Ext = "image/jpeg", ".jpg"
		w, h, err = decodeConfig(data)
		if err == nil && jpegOrientation(data) >= 5 {
			w, h = h, w // поворот на 90°: браузер покажет картинку «набок»
		}
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		info.MIME, info.Ext = "image/gif", ".gif"
		w, h, err = decodeConfig(data)
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		info.MIME, info.Ext = "image/webp", ".webp"
		w, h, err = webpSize(data)
	case bytes.HasPrefix(data, []byte("BM")):
		info.MIME, info.Ext = "image/bmp", ".bmp"
		w, h, err = bmpSize(data)
	default:
		return nil, fail("Неподдерживаемый формат. Допускаются SVG, PNG, JPEG, GIF, WebP и BMP")
	}
	if err != nil {
		return nil, fail("Файл изображения повреждён или не читается")
	}
	if w <= 0 || h <= 0 {
		return nil, fail("Не удалось определить размеры изображения")
	}
	if w > MaxSide || h > MaxSide {
		return nil, fail("Изображение слишком большое: сторона не должна превышать 16384 пикселей")
	}
	info.Width, info.Height = float64(w), float64(h)
	return &info, nil
}

func decodeConfig(data []byte) (int, int, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

var errShort = errors.New("rasterimg: слишком короткий файл")

// webpSize читает размеры из контейнера RIFF: VP8 (lossy), VP8L (lossless), VP8X (расширенный).
func webpSize(d []byte) (int, int, error) {
	if len(d) < 25 {
		return 0, 0, errShort
	}
	switch string(d[12:16]) {
	case "VP8 ":
		if len(d) < 30 {
			return 0, 0, errShort
		}
		if d[23] != 0x9d || d[24] != 0x01 || d[25] != 0x2a {
			return 0, 0, errors.New("webp: нет стартового кода VP8")
		}
		w := int(binary.LittleEndian.Uint16(d[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(d[28:30]) & 0x3fff)
		return w, h, nil
	case "VP8L":
		if d[20] != 0x2f {
			return 0, 0, errors.New("webp: нет сигнатуры VP8L")
		}
		b := binary.LittleEndian.Uint32(d[21:25])
		return int(b&0x3fff) + 1, int((b>>14)&0x3fff) + 1, nil
	case "VP8X":
		if len(d) < 30 {
			return 0, 0, errShort
		}
		w := int(d[24]) | int(d[25])<<8 | int(d[26])<<16
		h := int(d[27]) | int(d[28])<<8 | int(d[29])<<16
		return w + 1, h + 1, nil
	}
	return 0, 0, errors.New("webp: неизвестный формат блока")
}

// bmpSize читает размеры из заголовка DIB (высота может быть отрицательной — строки сверху вниз).
func bmpSize(d []byte) (int, int, error) {
	if len(d) < 26 {
		return 0, 0, errShort
	}
	switch hdr := binary.LittleEndian.Uint32(d[14:18]); {
	case hdr == 12: // BITMAPCOREHEADER
		return int(binary.LittleEndian.Uint16(d[18:20])), int(binary.LittleEndian.Uint16(d[20:22])), nil
	case hdr >= 40 && len(d) >= 26:
		w := int(int32(binary.LittleEndian.Uint32(d[18:22])))
		h := int(int32(binary.LittleEndian.Uint32(d[22:26])))
		if h < 0 {
			h = -h
		}
		return w, h, nil
	}
	return 0, 0, errors.New("bmp: неизвестный заголовок")
}

// jpegOrientation возвращает значение EXIF-тега Orientation (1–8) или 1, если его нет.
// Браузеры применяют его при показе, поэтому размеры плана должны с ним совпадать.
func jpegOrientation(d []byte) int {
	i := 2
	for i+4 <= len(d) && d[i] == 0xFF {
		marker := d[i+1]
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 || marker == 0xFF {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // начало данных / конец — EXIF уже не встретится
			return 1
		}
		n := int(binary.BigEndian.Uint16(d[i+2 : i+4]))
		if n < 2 || i+2+n > len(d) {
			return 1
		}
		seg := d[i+4 : i+2+n]
		if marker == 0xE1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func exifOrientation(t []byte) int {
	var bo binary.ByteOrder
	switch {
	case bytes.HasPrefix(t, []byte("II*\x00")):
		bo = binary.LittleEndian
	case bytes.HasPrefix(t, []byte("MM\x00*")):
		bo = binary.BigEndian
	default:
		return 1
	}
	if len(t) < 8 {
		return 1
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	count := int(bo.Uint16(t[off : off+2]))
	for k := 0; k < count; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:e+2]) == 0x0112 { // Orientation
			if v := int(bo.Uint16(t[e+8 : e+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
