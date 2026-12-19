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
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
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
	if t.ErrorCode != [4]byte{} {
		m.logger.Debug("Server has no banner", "error", string(t.GetField(hotline.FieldError).Data))
		return nil, nil
	}
	refNumField := t.GetField(hotline.FieldRefNum)
	sizeField := t.GetField(hotline.FieldTransferSize)
	if refNumField == nil || sizeField == nil || len(refNumField.Data) < 4 || len(sizeField.Data) < 4 {
		return nil, nil
	}
	var refNum [4]byte
	copy(refNum[:], refNumField.Data)
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       bannerReplyMsg{refNum: refNum, transferSize: binary.BigEndian.Uint32(sizeField.Data)},
	})
	return nil, nil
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
	copy(handshake[0:4], "HTXF")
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

// decodeBanner decodes banner data, keeping every frame of an animated GIF.
func decodeBanner(data []byte) (serverBanner, error) {
	if bytes.HasPrefix(data, []byte("GIF8")) {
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
