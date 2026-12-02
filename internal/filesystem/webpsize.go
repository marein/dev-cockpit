package filesystem

import (
	"bytes"
	"encoding/binary"
	"io"
)

// webpSize reads the size of a WebP file of size bytes out of its chunk
// headers, 0 and 0 for anything a browser would not draw at that size. The
// lossy and lossless bitstreams carry the size in their first bytes, the
// extended format names a canvas and holds the picture or the frames of an
// animation in the chunks after it. Only chunk headers and the first bytes of
// the picture are read, never the pixels.
//
// A file shorter than its RIFF header says is cut off and gets no size, like
// any broken one. A still picture whose bitstream size is not the canvas does
// not decode at all.
func webpSize(r io.ReaderAt, size int64) (width, height int) {
	var head [12]byte
	if !readFull(r, head[:], 0) || string(head[:4]) != "RIFF" || string(head[8:]) != "WEBP" {
		return 0, 0
	}
	end := 8 + int64(binary.LittleEndian.Uint32(head[4:8]))
	if end > size || end < 12+8 {
		return 0, 0
	}
	kind, from, to, ok := webpChunk(r, 12, end)
	if !ok {
		return 0, 0
	}
	switch kind {
	case "VP8 ", "VP8L":
		width, height = webpBitstream(r, kind, from, to)
	case "VP8X":
		width, height = webpExtended(r, from, to, end)
	}
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return 0, 0
	}
	return width, height
}

// webpChunk reads the header of the chunk at pos: its kind and where its
// payload lies. A chunk that runs past the end of the file is a broken one.
func webpChunk(r io.ReaderAt, pos, end int64) (kind string, from, to int64, ok bool) {
	var head [8]byte
	if pos+8 > end || !readFull(r, head[:], pos) {
		return "", 0, 0, false
	}
	from = pos + 8
	to = from + int64(binary.LittleEndian.Uint32(head[4:]))
	if to > end {
		return "", 0, 0, false
	}
	return string(head[:4]), from, to, true
}

// webpBitstream is the frame size a lossy or a lossless bitstream starts
// with, checked the way libwebp checks it before it decodes: a lossy one must
// start with a shown key frame, a lossless one with its signature and version
// zero.
func webpBitstream(r io.ReaderAt, kind string, from, to int64) (int, int) {
	var head [10]byte
	if kind == "VP8L" {
		if to-from < 5 || !readFull(r, head[:5], from) || head[0] != 0x2F {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(head[1:5])
		if bits>>29 != 0 {
			return 0, 0
		}
		return int(bits&0x3FFF) + 1, int(bits>>14&0x3FFF) + 1
	}
	if to-from < 10 || !readFull(r, head[:], from) {
		return 0, 0
	}
	tag := uint32(uint24(head[0:]))
	keyFrame, profile, shown, partition := tag&1 == 0, tag>>1&7, tag>>4&1 == 1, int64(tag>>5)
	if !keyFrame || profile > 3 || !shown || partition >= to-from || !bytes.Equal(head[3:6], []byte{0x9D, 0x01, 0x2A}) {
		return 0, 0
	}
	return int(binary.LittleEndian.Uint16(head[6:8]) & 0x3FFF), int(binary.LittleEndian.Uint16(head[8:10]) & 0x3FFF)
}

// The flags of the extended format's header that change what is drawn.
const (
	webpAnimated = 0x02
	webpExif     = 0x08
)

// maxExif bounds the Exif chunk read for its orientation. The tag sits in
// the first directory, a few dozen bytes in; a chunk this large carries a
// thumbnail, and one larger is not worth reading for a box.
const maxExif = 64 << 10

// webpExtended is the canvas of the extended format, as long as the chunks
// after it hold what the flags promise: the frames of an animation, or a
// still picture of exactly the canvas size.
//
// An Exif orientation that puts the picture on its side gives no size. A
// WebP's Exif is metadata the format leaves to the reader: Chromium draws
// such a file as it is stored, other browsers may turn it, and a box of the
// wrong shape is worse than none.
func webpExtended(r io.ReaderAt, from, to, end int64) (int, int) {
	var head [10]byte
	if to-from < 10 || !readFull(r, head[:], from) {
		return 0, 0
	}
	flags := head[0]
	width, height := uint24(head[4:])+1, uint24(head[7:])+1
	animation, pictured, walked := false, false, false
	pos := to + to&1
	for n := 0; n < maxChildren; n++ {
		if pos >= end {
			walked = true
			break
		}
		kind, start, stop, ok := webpChunk(r, pos, end)
		if !ok {
			return 0, 0
		}
		switch kind {
		case "ANIM":
			animation = true
		case "ANMF":
			if flags&webpAnimated == 0 || !animation || !webpFrameFits(r, start, stop, width, height) {
				return 0, 0
			}
			pictured = true
		case "VP8 ", "VP8L":
			if flags&webpAnimated != 0 || pictured {
				return 0, 0
			}
			w, h := webpBitstream(r, kind, start, stop)
			if w != width || h != height {
				return 0, 0
			}
			pictured = true
		case "EXIF":
			if stop-start > maxExif {
				return 0, 0
			}
			tiff := make([]byte, stop-start)
			if !readFull(r, tiff, start) || turnsSideways(exifOrientation(bytes.TrimPrefix(tiff, []byte("Exif\x00\x00")))) {
				return 0, 0
			}
		}
		if pictured && flags&webpExif == 0 {
			walked = true
			break
		}
		pos = stop + stop&1
	}
	if !pictured || !walked {
		return 0, 0
	}
	return width, height
}

// webpFrameFits says whether a frame of an animation lies inside the canvas,
// which libwebp asks of every frame before it plays one.
func webpFrameFits(r io.ReaderAt, from, to int64, width, height int) bool {
	var head [12]byte
	if to-from < 16 || !readFull(r, head[:], from) {
		return false
	}
	return uint24(head[0:])*2+uint24(head[6:])+1 <= width && uint24(head[3:])*2+uint24(head[9:])+1 <= height
}

func uint24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
