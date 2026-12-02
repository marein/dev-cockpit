package filesystem

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// The pictures in testdata/images: the WebP files are Chromium's own encoder
// output (canvas toBlob, lossy and lossless, with and without alpha). The
// simple lossy and lossless files hold the same bitstreams in a RIFF of their
// own, the animation and the Exif files wrap them the way webpmux does. The
// SVG files are what Inkscape, graphviz and an icon export write, and a hand
// written one. Every size below is the one Chromium draws the file at, and
// every zero one it draws at another size or not at all.
func TestImageSizeReadsTheSampleFiles(t *testing.T) {
	for name, want := range map[string][2]int{
		"lossy.webp":             {64, 40},
		"lossless.webp":          {64, 40},
		"extended.webp":          {64, 40},
		"extended-lossless.webp": {64, 40},
		"animated.webp":          {64, 40},
		"exif-upright.webp":      {64, 40},
		"exif-sideways.webp":     {0, 0},
		"broken.webp":            {0, 0},
		"truncated.webp":         {0, 0},
		"empty.webp":             {0, 0},
		"missing.webp":           {0, 0},
		"webp-named.png":         {64, 40},
		"svg-named.png":          {0, 0},
		"png-named.svg":          {0, 0},
		"px.svg":                 {120, 80},
		"icon.svg":               {24, 24},
		"inkscape.svg":           {794, 1123},
		"graphviz.svg":           {83, 155},
		"rotated.svg":            {120, 80},
		"viewbox.svg":            {0, 0},
		"percent.svg":            {0, 0},
		"em.svg":                 {0, 0},
		"nosize.svg":             {0, 0},
		"malformed.svg":          {0, 0},
		"gzipped.svg":            {0, 0},
		"truncated.svg":          {0, 0},
		"empty.svg":              {0, 0},
		"missing.svg":            {0, 0},
	} {
		width, height := ImageSize(filepath.Join("testdata", "images", name))
		if width != want[0] || height != want[1] {
			t.Errorf("%s reads as %dx%d, want %dx%d", name, width, height, want[0], want[1])
		}
	}
}

// countingReader counts the bytes a size reader asks for.
type countingReader struct {
	r    *os.File
	read int
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read += n
	return n, err
}

// A huge file is read for its headers alone: a WebP whose picture is
// followed by 64 MB of other chunks answers from its first bytes, and an SVG
// beyond the bound answers nothing without a read.
func TestImageSizeReadsOnlyTheHeadOfAHugeFile(t *testing.T) {
	dir := t.TempDir()
	lossy, err := os.ReadFile(filepath.Join("testdata", "images", "lossy.webp"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	const junk = 64 << 20
	body := append(extendedHeader(0, 64, 40), lossy[12:]...)
	body = append(body, "JUNK"...)
	body = binary.LittleEndian.AppendUint32(body, junk)
	huge := filepath.Join(dir, "huge.webp")
	if err := os.WriteFile(huge, riff(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Truncate(huge, int64(len(riff(body)))+junk); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if err := patchRIFFSize(huge); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if width, height := ImageSize(huge); width != 64 || height != 40 {
		t.Fatalf("huge webp reads as %dx%d, want 64x40", width, height)
	}
	file, err := os.Open(huge)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = file.Close() }()
	info, _ := file.Stat()
	counted := &countingReader{r: file}
	webpSize(counted, info.Size())
	if counted.read > 256 {
		t.Fatalf("huge webp read %d bytes for its size", counted.read)
	}

	svg := filepath.Join(dir, "huge.svg")
	doc := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80">`)
	doc = append(doc, bytes.Repeat([]byte(" "), maxSVG)...)
	doc = append(doc, "</svg>"...)
	if err := os.WriteFile(svg, doc, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if width, height := ImageSize(svg); width != 0 || height != 0 {
		t.Fatalf("huge svg reads as %dx%d, want nothing", width, height)
	}
	file, err = os.Open(svg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = file.Close() }()
	counted = &countingReader{r: file}
	svgSize(counted, int64(len(doc)))
	if counted.read != 0 {
		t.Fatalf("huge svg read %d bytes", counted.read)
	}
}

func patchRIFFSize(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	_, err = file.WriteAt(binary.LittleEndian.AppendUint32(nil, uint32(info.Size()-8)), 4)
	return err
}

func webpChunkBytes(kind string, payload []byte) []byte {
	out := append([]byte(kind), binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))...)
	out = append(out, payload...)
	if len(payload)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func riff(chunks ...[]byte) []byte {
	body := append([]byte("WEBP"), bytes.Join(chunks, nil)...)
	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

func uint24Bytes(v int) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16)} }

func extendedHeader(flags byte, width, height int) []byte {
	payload := append([]byte{flags, 0, 0, 0}, uint24Bytes(width-1)...)
	return webpChunkBytes("VP8X", append(payload, uint24Bytes(height-1)...))
}

func frame(x, y, width, height int, bitstream []byte) []byte {
	head := append(uint24Bytes(x/2), uint24Bytes(y/2)...)
	head = append(head, uint24Bytes(width-1)...)
	head = append(head, uint24Bytes(height-1)...)
	head = append(head, uint24Bytes(100)...)
	head = append(head, 0)
	return webpChunkBytes("ANMF", append(head, webpChunkBytes("VP8 ", bitstream)...))
}

func exifChunk(orientation int) []byte {
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, byte(orientation >> 8), byte(orientation), 0, 0, 0, 0, 0, 0}
	return webpChunkBytes("EXIF", tiff)
}

// sampleBitstreams are the lossy and the lossless bitstream of the samples,
// 64x40 both.
func sampleBitstreams(t testing.TB) (lossy, lossless []byte) {
	t.Helper()
	for _, name := range []string{"lossy.webp", "lossless.webp"} {
		data, err := os.ReadFile(filepath.Join("testdata", "images", name))
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		size := binary.LittleEndian.Uint32(data[16:20])
		if name == "lossy.webp" {
			lossy = data[20 : 20+size]
		} else {
			lossless = data[20 : 20+size]
		}
	}
	return lossy, lossless
}

func changed(b []byte, at int, value byte) []byte {
	out := append([]byte{}, b...)
	out[at] = value
	return out
}

// Headers made to break the reader, each of which a browser would not draw
// at the size it names, answer nothing, and those that only look odd keep
// their size.
func TestWebPSizeTakesNoHostileHeaderAtItsWord(t *testing.T) {
	lossy, lossless := sampleBitstreams(t)
	plain := riff(webpChunkBytes("VP8 ", lossy))
	frames := func(flags byte, frames ...[]byte) []byte {
		chunks := append([][]byte{extendedHeader(flags, 64, 40), webpChunkBytes("ANIM", make([]byte, 6))}, frames...)
		return riff(chunks...)
	}
	tiny := [][]byte{extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy)}
	for range maxChildren {
		tiny = append(tiny, webpChunkBytes("JUNK", nil))
	}
	for name, c := range map[string]struct {
		data []byte
		want [2]int
	}{
		"riff size past the end":         {changed(plain, 7, 0xFF), [2]int{}},
		"riff size of no chunk":          {append(append([]byte("RIFF"), 4, 0, 0, 0), "WEBP"...), [2]int{}},
		"not webp":                       {changed(plain, 8, 'X'), [2]int{}},
		"chunk past the riff":            {changed(plain, 19, 0x7F), [2]int{}},
		"unknown first chunk":            {riff(webpChunkBytes("JUNK", lossy)), [2]int{}},
		"lossy inter frame":              {riff(webpChunkBytes("VP8 ", changed(lossy, 0, lossy[0]|1))), [2]int{}},
		"lossy hidden frame":             {riff(webpChunkBytes("VP8 ", changed(lossy, 0, lossy[0]&^0x10))), [2]int{}},
		"lossy unknown profile":          {riff(webpChunkBytes("VP8 ", changed(lossy, 0, lossy[0]|0x0E))), [2]int{}},
		"lossy partition past the chunk": {riff(webpChunkBytes("VP8 ", changed(lossy, 2, 0xFF))), [2]int{}},
		"lossy without start code":       {riff(webpChunkBytes("VP8 ", changed(lossy, 3, 0))), [2]int{}},
		"lossy zero width":               {riff(webpChunkBytes("VP8 ", changed(changed(lossy, 6, 0), 7, 0))), [2]int{}},
		"lossy cut short":                {riff(webpChunkBytes("VP8 ", lossy[:9])), [2]int{}},
		"lossless bad signature":         {riff(webpChunkBytes("VP8L", changed(lossless, 0, 0x2E))), [2]int{}},
		"lossless version":               {riff(webpChunkBytes("VP8L", changed(lossless, 4, lossless[4]|0x20))), [2]int{}},
		"lossless cut short":             {riff(webpChunkBytes("VP8L", lossless[:4])), [2]int{}},
		"extended header cut short":      {riff(webpChunkBytes("VP8X", make([]byte, 9))), [2]int{}},
		"extended without a picture":     {riff(extendedHeader(0, 64, 40)), [2]int{}},
		"extended canvas too large":      {riff(extendedHeader(webpAnimated, 1<<24, 40), webpChunkBytes("ANIM", make([]byte, 6)), frame(0, 0, 64, 40, lossy)), [2]int{}},
		"extended canvas not the frame":  {riff(extendedHeader(0, 64, 41), webpChunkBytes("VP8 ", lossy)), [2]int{}},
		"extended two pictures":          {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), webpChunkBytes("VP8L", lossless)), [2]int{}},
		"extended lossy with alpha":      {riff(extendedHeader(0x10, 64, 40), webpChunkBytes("ALPH", []byte{0}), webpChunkBytes("VP8 ", lossy)), [2]int{64, 40}},
		"animation without its flag":     {frames(0, frame(0, 0, 64, 40, lossy)), [2]int{}},
		"animation without anim chunk":   {riff(extendedHeader(webpAnimated, 64, 40), frame(0, 0, 64, 40, lossy)), [2]int{}},
		"animation without frames":       {frames(webpAnimated), [2]int{}},
		"animation frame off the canvas": {frames(webpAnimated, frame(2, 0, 64, 40, lossy)), [2]int{}},
		"animation frame cut short":      {frames(webpAnimated, webpChunkBytes("ANMF", make([]byte, 15))), [2]int{}},
		"animation of a still picture":   {riff(extendedHeader(webpAnimated, 64, 40), webpChunkBytes("ANIM", make([]byte, 6)), webpChunkBytes("VP8 ", lossy)), [2]int{}},
		"exif turned upside down":        {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), exifChunk(3)), [2]int{64, 40}},
		"exif on its side":               {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), exifChunk(8)), [2]int{}},
		"exif on its side with prefix":   {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), webpChunkBytes("EXIF", append([]byte("Exif\x00\x00"), exifChunk(6)[8:]...))), [2]int{}},
		"exif before the picture":        {riff(extendedHeader(webpExif, 64, 40), exifChunk(6), webpChunkBytes("VP8 ", lossy)), [2]int{}},
		"exif flagged and absent":        {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy)), [2]int{64, 40}},
		"exif that is no tiff":           {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), webpChunkBytes("EXIF", []byte("nonsense"))), [2]int{64, 40}},
		"exif too large to read":         {riff(extendedHeader(webpExif, 64, 40), webpChunkBytes("VP8 ", lossy), webpChunkBytes("EXIF", make([]byte, maxExif+2))), [2]int{}},
		"exif beyond the walk":           {riff(tiny...), [2]int{}},
	} {
		width, height := webpSize(bytes.NewReader(c.data), int64(len(c.data)))
		if width != c.want[0] || height != c.want[1] {
			t.Errorf("%s reads as %dx%d, want %dx%d", name, width, height, c.want[0], c.want[1])
		}
	}
}

func FuzzWebPSize(f *testing.F) {
	for _, name := range []string{"lossy.webp", "lossless.webp", "extended.webp", "extended-lossless.webp", "animated.webp", "exif-upright.webp", "broken.webp", "truncated.webp"} {
		data, err := os.ReadFile(filepath.Join("testdata", "images", name))
		if err != nil {
			f.Fatalf("read: %v", err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		width, height := webpSize(bytes.NewReader(data), int64(len(data)))
		if (width == 0) != (height == 0) || width < 0 || height < 0 || width > maxSide || height > maxSide {
			t.Fatalf("reads as %dx%d", width, height)
		}
	})
}
