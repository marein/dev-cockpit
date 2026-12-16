package filesystem

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg"`

func svgSizeOf(doc string) (int, int) {
	return svgSize(bytes.NewReader([]byte(doc)), int64(len(doc)))
}

// Every size here is the one Chromium draws the document at. Every zero is a
// document it draws at another size, at a size no length names, or not at
// all, and those where another browser might draw it otherwise.
func TestSVGSizeTakesOnlyWhatABrowserDrawsAtThatSize(t *testing.T) {
	for doc, want := range map[string][2]int{
		svgOpen + ` width="120" height="80"/>`:                                                                       {120, 80},
		"\xEF\xBB\xBF  \n" + svgOpen + "\n  width = ' 120 '\n  height=\"\n80\t\"\n></svg>":                           {120, 80},
		svgOpen + ` width="120PX" height="+80Px"/>`:                                                                  {120, 80},
		svgOpen + ` width="1.2e2" height=".8E2"/>`:                                                                   {120, 80},
		svgOpen + ` width="595.28px" height="841.89px"/>`:                                                            {595, 842},
		svgOpen + ` width="1in" height="2.54cm"/>`:                                                                   {96, 96},
		svgOpen + ` width="72pt" height="6pc"/>`:                                                                     {96, 96},
		svgOpen + ` width="25.4mm" height="101.6q"/>`:                                                                {96, 96},
		`<svg:svg xmlns:svg="http://www.w3.org/2000/svg" width="120" height="80"></svg:svg>`:                         {120, 80},
		`<!-- <svg width="1" height="1"> -->` + svgOpen + ` width="120" height="80"/><!-- end -->`:                   {120, 80},
		`<?xml version="1.0"?><?other a > b?>` + "\r\n" + svgOpen + ` width="120" height="80"/>`:                     {120, 80},
		svgOpen + ` width="120" height="80"><style><![CDATA[.a{stroke-width:2;fill:red}]]></style></svg>`:            {120, 80},
		svgOpen + ` width="120" height="80" style="stroke-width: 2; background: white"/>`:                            {120, 80},
		svgOpen + ` width="120" height="80" xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="#a"/></svg>`: {120, 80},
		svgOpen + ` viewBox="0 0 300 150"/>`:                                                                         {0, 0},
		svgOpen + ` width="100%" height="100%" viewBox="0 0 300 150"/>`:                                              {0, 0},
		svgOpen + ` width="auto" height="auto" viewBox="0 0 300 150"/>`:                                              {0, 0},
		svgOpen + ` width="200" viewBox="0 0 100 50"/>`:                                                              {0, 0},
		svgOpen + ` width="" height="80" viewBox="0 0 100 50"/>`:                                                     {0, 0},
		svgOpen + ` width="10em" height="5em"/>`:                                                                     {0, 0},
		svgOpen + ` width="10ex" height="5rem"/>`:                                                                    {0, 0},
		svgOpen + ` width="10vw" height="5vh"/>`:                                                                     {0, 0},
		svgOpen + ` width="calc(100px + 20px)" height="80"/>`:                                                        {0, 0},
		svgOpen + ` width="120 px" height="80"/>`:                                                                    {0, 0},
		svgOpen + ` width="120" height="80."/>`:                                                                      {0, 0},
		svgOpen + ` width="0x50" height="80"/>`:                                                                      {0, 0},
		svgOpen + ` width="0" height="80"/>`:                                                                         {0, 0},
		svgOpen + ` width="-120" height="80"/>`:                                                                      {0, 0},
		svgOpen + ` width="0.4" height="80"/>`:                                                                       {0, 0},
		svgOpen + ` width="99999" height="80"/>`:                                                                     {0, 0},
		svgOpen + ` width="1e999" height="80"/>`:                                                                     {0, 0},
		svgOpen + ` width="NaN" height="Infinity"/>`:                                                                 {0, 0},
		svgOpen + `/>`: {0, 0},
		svgOpen + ` width="120" height="80" style="width: 240px"/>`:                                                            {0, 0},
		svgOpen + ` width="120" height="80" style="MAX-HEIGHT :60px"/>`:                                                        {0, 0},
		svgOpen + ` width="120" height="80"><style>svg { width: 300px }</style></svg>`:                                         {0, 0},
		svgOpen + ` width="120" width="200" height="80"/>`:                                                                     {0, 0},
		`<svg width="120" height="80"/>`:                                                                                       {0, 0},
		`<svg xmlns="http://www.w3.org/2000/svg2" width="120" height="80"/>`:                                                   {0, 0},
		`<html><body>` + svgOpen + ` width="120" height="80"/></body></html>`:                                                  {0, 0},
		svgOpen + ` width="120" height="80"><use xlink:href="#a"/></svg>`:                                                      {0, 0},
		svgOpen + ` width="120" height="80"><foo:bar/></svg>`:                                                                  {0, 0},
		svgOpen + ` width="120" height="80"><text>R&D</text></svg>`:                                                            {0, 0},
		svgOpen + ` width="120" height="80"><g></svg>`:                                                                         {0, 0},
		svgOpen + ` width="120" height="80"></svg`:                                                                             {0, 0},
		svgOpen + ` width="120 height="80"/>`:                                                                                  {0, 0},
		svgOpen + ` width="120" height="80"`:                                                                                   {0, 0},
		svgOpen + ` width="120" height="80"/>trailing`:                                                                         {0, 0},
		`leading` + svgOpen + ` width="120" height="80"/>`:                                                                     {0, 0},
		svgOpen + ` width="120" height="80"/>` + svgOpen + `/>`:                                                                {0, 0},
		`<?xml version="1.0" encoding="ISO-8859-1"?>` + svgOpen + ` width="120" height="80"><text>` + "\xe9" + `</text></svg>`: {0, 0},
		`<?xml version="1.1"?>` + svgOpen + ` width="120" height="80"/>`:                                                       {0, 0},
		`<!DOCTYPE svg [<!ENTITY w "120">]>` + svgOpen + ` width="&w;" height="80"/>`:                                          {0, 0},
		svgOpen + ` width="120" height="80"><text>` + "\xff" + `</text></svg>`:                                                 {0, 0},
		svgOpen + ` width="120" height="80"><text>` + "\x01" + `</text></svg>`:                                                 {0, 0},
		"\xff\xfe<\x00s\x00v\x00g\x00":                                                                                         {0, 0},
		"\x1f\x8b\x08\x00":                                                                                                     {0, 0},
		"":                                                                                                                     {0, 0},
	} {
		width, height := svgSizeOf(doc)
		if width != want[0] || height != want[1] {
			t.Errorf("%q reads as %dx%d, want %dx%d", doc, width, height, want[0], want[1])
		}
	}
}

func FuzzSVGSize(f *testing.F) {
	for _, name := range []string{"px.svg", "icon.svg", "inkscape.svg", "graphviz.svg", "viewbox.svg", "percent.svg", "malformed.svg"} {
		data, err := os.ReadFile(filepath.Join("testdata", "images", name))
		if err != nil {
			f.Fatalf("read: %v", err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		width, height := svgSize(bytes.NewReader(data), int64(len(data)))
		if (width == 0) != (height == 0) || width < 0 || height < 0 || width > maxSide || height > maxSide {
			t.Fatalf("reads as %dx%d", width, height)
		}
	})
}
