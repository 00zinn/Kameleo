package converter

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"

	xdraw "golang.org/x/image/draw"
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// StandardIconSizes defines the multi-resolution frames embedded in generated .ico files.
var StandardIconSizes = []int{16, 24, 32, 48, 64, 128, 256}

// EncodeMultiICO writes a multi-resolution RGBA PNG-compressed Windows .ico file.
func EncodeMultiICO(w io.Writer, src image.Image, sizes []int) error {
	if len(sizes) == 0 {
		sizes = StandardIconSizes
	}

	frames := make([][]byte, 0, len(sizes))
	validSizes := make([]int, 0, len(sizes))

	for _, sz := range sizes {
		if sz <= 0 || sz > 256 {
			continue
		}
		square := fitSquareTransparent(src, sz)
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, square); err != nil {
			return err
		}
		frames = append(frames, buf.Bytes())
		validSizes = append(validSizes, sz)
	}
	if len(frames) == 0 {
		return fmt.Errorf("không tạo được khung hình ICO hợp lệ")
	}

	// ICONDIR header (6 bytes)
	header := make([]byte, 6)
	binary.LittleEndian.PutUint16(header[0:2], 0)
	binary.LittleEndian.PutUint16(header[2:4], 1) // 1 = Icon
	binary.LittleEndian.PutUint16(header[4:6], uint16(len(frames)))
	if _, err := w.Write(header); err != nil {
		return err
	}

	offset := uint32(6 + 16*len(frames))
	for i, data := range frames {
		sz := validSizes[i]
		var dimByte byte
		if sz < 256 {
			dimByte = byte(sz)
		}
		entry := make([]byte, 16)
		entry[0] = dimByte
		entry[1] = dimByte
		entry[2] = 0 // ColorCount
		entry[3] = 0 // Reserved
		binary.LittleEndian.PutUint16(entry[4:6], 1)  // Planes
		binary.LittleEndian.PutUint16(entry[6:8], 32) // BitCount
		binary.LittleEndian.PutUint32(entry[8:12], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:16], offset)
		if _, err := w.Write(entry); err != nil {
			return err
		}
		offset += uint32(len(data))
	}

	for _, data := range frames {
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return nil
}

// fitSquareTransparent scales src proportionally and centers it on a sz x sz transparent RGBA canvas.
func fitSquareTransparent(src image.Image, sz int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, sz, sz))
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}

	var dw, dh int
	if sw >= sh {
		dw = sz
		dh = (sh*sz + sw/2) / sw
		if dh < 1 {
			dh = 1
		}
	} else {
		dh = sz
		dw = (sw*sz + sh/2) / sh
		if dw < 1 {
			dw = 1
		}
	}
	ox := (sz - dw) / 2
	oy := (sz - dh) / 2
	targetRect := image.Rect(ox, oy, ox+dw, oy+dh)
	xdraw.CatmullRom.Scale(dst, targetRect, src, b, draw.Over, nil)
	return dst
}

// DecodeICO extracts the highest-resolution image frame from a Windows .ico file.
func DecodeICO(data []byte) (image.Image, error) {
	if len(data) < 22 {
		return nil, fmt.Errorf("tệp ICO quá ngắn hoặc bị hỏng")
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	icoType := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || (icoType != 1 && icoType != 2) || count <= 0 || len(data) < 6+count*16 {
		return nil, fmt.Errorf("định dạng header ICO không hợp lệ")
	}

	bestIdx := -1
	bestScore := -1
	var bestOffset, bestSize uint32

	for i := 0; i < count; i++ {
		base := 6 + i*16
		w := int(data[base])
		if w == 0 {
			w = 256
		}
		h := int(data[base+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[base+6 : base+8]))
		sz := binary.LittleEndian.Uint32(data[base+8 : base+12])
		off := binary.LittleEndian.Uint32(data[base+12 : base+16])
		if uint64(off)+uint64(sz) > uint64(len(data)) || sz < 8 {
			continue
		}
		score := w*h*100 + bpp
		if score > bestScore {
			bestScore = score
			bestIdx = i
			bestOffset = off
			bestSize = sz
		}
	}
	if bestIdx < 0 {
		return nil, fmt.Errorf("không tìm thấy frame hợp lệ trong tệp ICO")
	}

	frame := data[bestOffset : bestOffset+bestSize]
	if len(frame) >= 8 && bytes.Equal(frame[:8], pngMagic) {
		return png.Decode(bytes.NewReader(frame))
	}
	return decodeICODIB(frame)
}

func decodeICODIB(dib []byte) (image.Image, error) {
	if len(dib) < 40 {
		return nil, fmt.Errorf("DIB frame trong ICO quá ngắn")
	}
	headerSize := binary.LittleEndian.Uint32(dib[0:4])
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	heightTotal := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bpp := binary.LittleEndian.Uint16(dib[14:16])
	compression := binary.LittleEndian.Uint32(dib[16:20])

	height := heightTotal / 2
	if width <= 0 || height <= 0 || compression != 0 || (bpp != 32 && bpp != 24) {
		return nil, fmt.Errorf("DIB ICO nén hoặc hệ màu %d-bit cần giải mã qua FFmpeg", bpp)
	}

	bytesPerPixel := int(bpp) / 8
	rowStride := ((width*bytesPerPixel + 3) / 4) * 4
	pixelStart := int(headerSize)
	if pixelStart+rowStride*height > len(dib) {
		return nil, fmt.Errorf("dữ liệu điểm ảnh DIB ICO không đầy đủ")
	}

	maskStride := ((width + 31) / 32) * 4
	maskStart := pixelStart + rowStride*height
	hasMask := maskStart+maskStride*height <= len(dib)

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		srcY := height - 1 - y
		row := dib[pixelStart+srcY*rowStride:]
		for x := 0; x < width; x++ {
			p := x * bytesPerPixel
			b := row[p]
			g := row[p+1]
			r := row[p+2]
			a := byte(255)
			if bpp == 32 {
				a = row[p+3]
			} else if hasMask {
				maskRow := dib[maskStart+srcY*maskStride:]
				if (maskRow[x/8] & (0x80 >> (x % 8))) != 0 {
					a = 0
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	return img, nil
}
