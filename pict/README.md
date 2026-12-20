# pict

A pure Go decoder for Apple QuickDraw PICT pictures, the classic Mac OS
picture format. It has no dependencies outside the standard library.

```go
import (
	"image"
	_ "github.com/jhalter/mobius-hotline-client/pict" // registers "pict"
)

img, format, err := image.Decode(f) // format == "pict"
```

or directly:

```go
config, err := pict.DecodeConfig(r) // check the size first
img, err := pict.Decode(r)
```

## What it draws

A PICT file is a recording of QuickDraw drawing commands. Most pictures in
the wild (screenshots, scans, artwork) are bitmaps, often wrapped in
QuickTime compression, and those are what this package draws:

| | |
|---|---|
| Versions | PICT 1, PICT 2 and extended PICT 2, with or without the 512-byte file header |
| Bitmaps | `BitsRect`, `BitsRgn`, `PackBitsRect`, `PackBitsRgn`: 1-bit bitmaps, and 1, 2, 4 and 8-bit indexed pixel maps with their color tables |
| Direct color | `DirectBitsRect`, `DirectBitsRgn`: 16 and 32-bit, in every packing QuickDraw writes |
| QuickTime | Compressed images (opcode `0x8200`) in the JPEG and PNG codecs. The bitmap QuickTime writes after the image for readers without QuickTime is skipped; with any other codec, that bitmap is drawn instead. |

Vector drawing (lines, shapes, regions, polygons, text) is read past but not
drawn, and clipping regions and transfer modes are not applied. A picture
with nothing the package can draw returns `pict.ErrNoImage`.

Bitmaps are scaled to their destination rectangles with nearest-neighbor
sampling, as QuickDraw's `CopyBits` does, onto a white canvas the size of the
picture frame.

## Safety

The decoder is fuzzed (`go test -fuzz FuzzDecode`). Lengths read from a
damaged picture never allocate more than the input actually holds. `Decode`
refuses pictures over 2^28 pixels; call `DecodeConfig` to check a picture's
size before decoding untrusted input.

## References

- Inside Macintosh: Imaging With QuickDraw, Appendix A, "Picture Opcodes"
- Apple Technical Note TN1023, "Understanding PackBits"
- Inside QuickTime, "Compressed Picture Data"
