package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg" // JPEG server banners
	_ "image/png"  // PNG server banners
	"io"
	"net/url"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// maxBannerBytes bounds how much banner data the client will accept.
const maxBannerBytes = 2 << 20

// bannerReplyMsg carries the server's answer to a banner download request.
type bannerReplyMsg struct {
	refNum       [4]byte
	transferSize uint32
}

// maxBannerPixels bounds the decoded size of all of a banner's frames.
const maxBannerPixels = 16 << 20

// minBannerFrameDelay caps an animated banner at 10 frames a second. Each
// frame is a new picture that Bubble Tea encodes and sends whole, and the
// terminal decodes and swaps it in; some terminals flash while swapping. GIFs
// often use delays of 20 to 50ms, so frames that would show sooner than this
// are dropped and their time given to the frame before, keeping the
// animation's speed.
const minBannerFrameDelay = 100 * time.Millisecond

// hiddenBannerCheck is how often a paused banner checks whether it is back
// on screen.
const hiddenBannerCheck = 250 * time.Millisecond

// bannerLoadedMsg carries a decoded server banner.
type bannerLoadedMsg struct {
	banner serverBanner
}

// serverBanner is a server's banner picture. An animated GIF has one full
// frame per step; other pictures have a single frame.
type serverBanner struct {
	frames []image.Image
	delays []time.Duration
	loop   bool // play the frames again after the last one
}

// bannerFrameMsg advances a session's banner animation. seq ties the tick to
// the banner it was scheduled for, so a replaced banner's ticks stop.
type bannerFrameMsg struct {
	seq int
}

// bannerFrameTick schedules the next frame of a banner animation.
func bannerFrameTick(sessionID string, seq int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: bannerFrameMsg{seq: seq}}
	})
}

// HandleDownloadBanner handles the reply to TranDownloadBanner. Servers that
// have no banner, or don't support the request, answer with an error; the
// banner is decoration, so that is ignored rather than reported.
func (m *Model) HandleDownloadBanner(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if t.ErrorCode != 0 {
		m.logger.Debug("Server has no banner", "error", string(t.Field(hotline.FieldError).Data))
		return nil, nil
	}
	refNumField := t.Field(hotline.FieldRefNum)
	transferSize, hasTransferSize := fieldUint32(t, hotline.FieldTransferSize)
	if refNumField == nil || len(refNumField.Data) < 4 || !hasTransferSize {
		return nil, nil
	}
	var refNum [4]byte
	copy(refNum[:], refNumField.Data)
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       bannerReplyMsg{refNum: refNum, transferSize: transferSize},
	})
	return nil, nil
}

// maxBannerLinkLength bounds the web address accepted for a banner.
const maxBannerLinkLength = 1024

// HandleServerBanner handles the server's announcement of its banner, which
// may carry a web address: for a picture, the page that clicking it opens.
// The picture itself is requested at login; see loginAccepted.
func (m *Model) HandleServerBanner(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       bannerLinkMsg{url: bannerLink(t.Field(hotline.FieldBannerURL).Data)},
	})
	return nil, nil
}

// bannerLink returns the web address in a banner announcement, or "" if it
// has none that is safe to show as a link. The address comes from the
// server, so only plain ASCII web addresses are taken, and none with a user
// name, which can pass for the site's name.
func bannerLink(data []byte) string {
	if len(data) > maxBannerLinkLength || bytes.ContainsFunc(data, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return ""
	}
	u, err := url.Parse(string(data))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return string(data)
}

// reduceBannerReply starts the banner download over the transfer port.
func (m *Model) reduceBannerReply(session *ServerSession, reply bannerReplyMsg) tea.Cmd {
	if reply.transferSize == 0 || reply.transferSize > maxBannerBytes {
		return nil
	}
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		m.logger.Debug("Skipping server banner", "err", err)
		return nil
	}
	sessionID := session.ID
	dialContext := m.transferDialContext(session)
	logger := m.logger
	return func() tea.Msg {
		banner, err := fetchServerBanner(serverAddr, reply, dialContext)
		if err != nil {
			logger.Debug("Server banner unavailable", "err", err)
			return nil
		}
		return SessionMsg{SessionID: sessionID, Msg: bannerLoadedMsg{banner: banner}}
	}
}

// fetchServerBanner downloads and decodes a server banner. Unlike a file
// download, the banner arrives as raw image data with no flattened file
// header.
func fetchServerBanner(serverAddr string, reply bannerReplyMsg, dialContext dialContextFunc) (serverBanner, error) {
	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return serverBanner{}, err
	}
	conn, err := dialFileTransfer(ftAddr, dialContext)
	if err != nil {
		return serverBanner{}, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close() }()

	handshake := make([]byte, 16)
	copy(handshake[0:4], hotline.HTXF)
	copy(handshake[4:8], reply.refNum[:])
	if err := writeFull(conn, handshake); err != nil {
		return serverBanner{}, fmt.Errorf("handshake: %w", err)
	}

	data := make([]byte, reply.transferSize)
	if _, err := io.ReadFull(conn, data); err != nil {
		return serverBanner{}, fmt.Errorf("read banner: %w", err)
	}
	return decodeBanner(data)
}

// decodeBanner decodes banner data, keeping every frame of an animated GIF,
// within maxBannerPixels (see decodePicture).
func decodeBanner(data []byte) (serverBanner, error) {
	return decodePicture(data, maxBannerPixels)
}

// decodePicture decodes a picture from a server, keeping every frame of an
// animated GIF.
//
// The data comes from the server, so nothing is decoded until its size is
// known to be within maxPixels: decoders allocate the whole picture from the
// dimensions in its header, so a few bytes claiming 60000×60000 pixels would
// otherwise ask for gigabytes. An animated GIF is cut after the last frame
// that keeps the frames' total area within maxPixels.
func decodePicture(data []byte, maxPixels int64) (serverBanner, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return serverBanner{}, fmt.Errorf("decode banner: %w", err)
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return serverBanner{}, fmt.Errorf("decode banner: %d×%d picture is too large", config.Width, config.Height)
	}
	if format == "gif" {
		data, err = limitGIFFrames(data, maxPixels)
		if err != nil {
			return serverBanner{}, fmt.Errorf("decode banner: %w", err)
		}
		g, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil {
			return serverBanner{}, fmt.Errorf("decode banner: %w", err)
		}
		return gifBanner(g), nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return serverBanner{}, fmt.Errorf("decode banner: %w", err)
	}
	return serverBanner{frames: []image.Image{img}}, nil
}

// limitGIFFrames returns the GIF in data cut after the last frame that keeps
// the frames' total area within maxPixels, so that gif.DecodeAll, which
// keeps every frame in memory, cannot be made to allocate without bound by
// a short file of many highly compressed frames. It reads only the block
// structure and does not decompress anything. A GIF that already fits is
// returned as it is. It fails if no frame fits or the structure is broken.
func limitGIFFrames(data []byte, maxPixels int64) ([]byte, error) {
	const (
		headerSize     = 6 // "GIF87a" or "GIF89a"
		screenDescSize = 7
		imageDescSize  = 9 // after the 0x2C separator
		hasColorTable  = 0x80
		extension      = 0x21
		imageSeparator = 0x2C
		trailer        = 0x3B
	)
	errBroken := fmt.Errorf("gif: broken block structure")

	colorTableSize := func(packed byte) int {
		if packed&hasColorTable == 0 {
			return 0
		}
		return 3 << ((packed & 0x07) + 1)
	}
	// skipSubBlocks returns the offset after the data sub-blocks at pos and
	// the zero-length block that ends them.
	skipSubBlocks := func(pos int) (int, bool) {
		for pos < len(data) {
			size := int(data[pos])
			pos++
			if size == 0 {
				return pos, true
			}
			pos += size
		}
		return 0, false
	}

	pos := headerSize + screenDescSize
	if len(data) < pos {
		return nil, errBroken
	}
	pos += colorTableSize(data[headerSize+4])

	var area int64
	frameEnd := -1 // offset after the last frame that fits
	for pos < len(data) {
		switch data[pos] {
		case trailer:
			return data, nil
		case extension:
			if pos+2 > len(data) {
				return nil, errBroken
			}
			next, ok := skipSubBlocks(pos + 2)
			if !ok {
				return nil, errBroken
			}
			pos = next
		case imageSeparator:
			if pos+1+imageDescSize > len(data) {
				return nil, errBroken
			}
			desc := data[pos+1 : pos+1+imageDescSize]
			width := int64(binary.LittleEndian.Uint16(desc[4:6]))
			height := int64(binary.LittleEndian.Uint16(desc[6:8]))
			area += width * height
			if area > maxPixels {
				if frameEnd < 0 {
					return nil, fmt.Errorf("gif: first frame is too large")
				}
				return append(data[:frameEnd:frameEnd], trailer), nil
			}
			// Skip the descriptor, any local color table and the LZW
			// minimum code size byte.
			next := pos + 1 + imageDescSize + colorTableSize(desc[8]) + 1
			if next > len(data) {
				return nil, errBroken
			}
			next, ok := skipSubBlocks(next)
			if !ok {
				return nil, errBroken
			}
			pos = next
			frameEnd = pos
		default:
			return nil, errBroken
		}
	}
	// Every frame fits, but there is no trailer: leave that to the decoder.
	return data, nil
}

// gifBanner turns a GIF's frames, which may each cover only part of the
// picture, into full frames, following each frame's disposal method.
func gifBanner(g *gif.GIF) serverBanner {
	bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	if bounds.Empty() && len(g.Image) > 0 {
		bounds = g.Image[0].Bounds()
	}
	banner := serverBanner{loop: g.LoopCount != -1}
	if bounds.Empty() {
		return banner
	}
	maxFrames := max(maxBannerPixels/(bounds.Dx()*bounds.Dy()), 1)

	canvas := image.NewRGBA(bounds)
	for i, frame := range g.Image {
		if i == maxFrames {
			break
		}
		var disposal byte
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		var previous *image.RGBA
		if disposal == gif.DisposalPrevious {
			previous = cloneRGBA(canvas)
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		banner.frames = append(banner.frames, cloneRGBA(canvas))

		// Browsers treat delays under 20ms as 100ms, and GIFs rely on it.
		delay := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] >= 2 {
			delay = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		banner.delays = append(banner.delays, delay)

		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = previous
		}
	}
	banner.frames, banner.delays = throttleFrames(banner.frames, banner.delays)
	return banner
}

// throttleFrames drops frames that would show less than minBannerFrameDelay
// after the one before, adding their time to the frame kept, so the
// animation runs at the same speed with fewer picture swaps.
func throttleFrames(frames []image.Image, delays []time.Duration) ([]image.Image, []time.Duration) {
	var keptFrames []image.Image
	var keptDelays []time.Duration
	for i := 0; i < len(frames); {
		delay := delays[i]
		next := i + 1
		for delay < minBannerFrameDelay && next < len(frames) {
			delay += delays[next]
			next++
		}
		keptFrames = append(keptFrames, frames[i])
		keptDelays = append(keptDelays, delay)
		i = next
	}
	return keptFrames, keptDelays
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}
