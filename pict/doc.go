// Package pict decodes Apple QuickDraw PICT pictures, the classic Mac OS
// picture format.
//
// A PICT file is a recording of QuickDraw drawing commands (opcodes). Most
// pictures found in the wild, such as screenshots, scans and artwork, hold
// one or more bitmaps, often wrapped in QuickTime compression. This package
// draws those:
//
//   - PICT version 1 and version 2 (including extended version 2) pictures,
//     with or without the 512-byte header that PICT files begin with
//   - BitsRect, BitsRgn, PackBitsRect and PackBitsRgn bitmaps: 1-bit
//     bitmaps and 1, 2, 4 and 8-bit indexed pixel maps with their color
//     tables
//   - DirectBitsRect and DirectBitsRgn pixel maps: 16 and 32-bit color, in
//     every packing QuickDraw writes
//   - QuickTime-compressed images (opcode 0x8200) in the JPEG and PNG
//     codecs. QuickTime writes a bitmap after the compressed image for
//     readers without QuickTime; once the compressed image is drawn, that
//     bitmap is skipped. When the codec is not supported, the bitmap is drawn
//     instead.
//
// Vector drawing (lines, shapes, regions, polygons and text) is read past
// but not drawn, nor are clipping regions and transfer modes applied: a
// bitmap is copied onto the picture as it is. A picture with nothing this
// package can draw fails with [ErrNoImage].
//
// Importing the package registers the "pict" format with the image package,
// so [image.Decode] and [image.DecodeConfig] recognize PICT data:
//
//	import _ "github.com/jhalter/mobius-hotline-client/pict"
//
// Pictures are decoded onto a white canvas the size of the picture frame,
// with its origin at (0, 0). Decode refuses pictures larger than 2^28
// pixels; use DecodeConfig to check a picture's size before decoding it.
//
// The format is described in Inside Macintosh: Imaging With QuickDraw,
// Appendix A, and Apple Technical Note TN1023.
package pict
