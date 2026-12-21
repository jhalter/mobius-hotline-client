package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"path"
	"strings"

	"github.com/jhalter/go-hotline"
)

// A Hotline bookmark file is a server bookmark as the classic Hotline client
// saves it: a file of type 'HTbm' and creator 'HTLC' (".hbm" on Windows),
// named for the server. Servers often offer them in their file lists so
// visitors can find other servers. Its data fork is:
//
//	'HTsc'           4 bytes
//	version          2 bytes, 1
//	reserved         128 bytes
//	login length     2 bytes, then the login in a 32 byte field
//	password length  2 bytes, then the password in a 32 byte field
//	address length   2 bytes, then the address in a 256 byte field
//
// 460 bytes in all. The password is in the clear. The address is a host name
// or IP address, with or without a port.

// hotlineBookmarkSignature starts a Hotline bookmark file's data fork.
var hotlineBookmarkSignature = []byte("HTsc")

const (
	hotlineBookmarkTypeCode  = "HTbm"
	hotlineBookmarkExtension = ".hbm"

	hotlineBookmarkHeaderSize = 4 + 2 + 128
	hotlineBookmarkLoginSize  = 32
	hotlineBookmarkPassSize   = 32
	hotlineBookmarkAddrSize   = 256
	hotlineBookmarkSize       = hotlineBookmarkHeaderSize +
		2 + hotlineBookmarkLoginSize + 2 + hotlineBookmarkPassSize + 2 + hotlineBookmarkAddrSize

	// maxQuickviewBookmarkBytes bounds how much of a bookmark file is read:
	// a real one is 460 bytes.
	maxQuickviewBookmarkBytes = 4 << 10

	// defaultHotlinePort is the port a bookmark's address means when it
	// names none.
	defaultHotlinePort = "5500"
)

// errNotHotlineBookmark reports a file that isn't a Hotline bookmark the
// client can read.
var errNotHotlineBookmark = errors.New("this file isn't a Hotline bookmark that can be read")

// hotlineBookmark is the server a Hotline bookmark file names.
type hotlineBookmark struct {
	Addr     string
	Login    string
	Password string
}

// isHotlineBookmarkFile reports whether a file in a server's list is a
// Hotline bookmark, by its type code or its extension.
func isHotlineBookmarkFile(name string, typeCode hotline.FourCC) bool {
	return typeCode == hotlineBookmarkTypeCode ||
		strings.EqualFold(path.Ext(name), hotlineBookmarkExtension)
}

// isHotlineBookmarkData reports whether data starts like a Hotline bookmark.
func isHotlineBookmarkData(data []byte) bool {
	return bytes.HasPrefix(data, hotlineBookmarkSignature)
}

// parseHotlineBookmark reads a Hotline bookmark file's data fork. Text is
// decoded from Mac Roman unless it is UTF-8, and made safe to draw.
func parseHotlineBookmark(data []byte) (hotlineBookmark, error) {
	if len(data) < hotlineBookmarkSize || !isHotlineBookmarkData(data) {
		return hotlineBookmark{}, errNotHotlineBookmark
	}
	if binary.BigEndian.Uint16(data[4:6]) == 0 {
		return hotlineBookmark{}, errNotHotlineBookmark
	}

	rest := data[hotlineBookmarkHeaderSize:]
	var fields [3][]byte
	for i, size := range []int{hotlineBookmarkLoginSize, hotlineBookmarkPassSize, hotlineBookmarkAddrSize} {
		n := int(binary.BigEndian.Uint16(rest[0:2]))
		if n > size {
			return hotlineBookmark{}, errNotHotlineBookmark
		}
		fields[i] = rest[2 : 2+n]
		rest = rest[2+size:]
	}

	bookmark := hotlineBookmark{
		Login:    hotlineText(fields[0]),
		Password: hotlineText(fields[1]),
		Addr:     strings.TrimSpace(hotlineText(fields[2])),
	}
	if bookmark.Addr == "" || strings.ContainsAny(bookmark.Addr, " \t\n/") {
		return hotlineBookmark{}, errNotHotlineBookmark
	}
	return bookmark, nil
}

// bookmarkAddress is a bookmark's address with the port it means: the
// default Hotline port when it names none.
func bookmarkAddress(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	host := strings.TrimSuffix(strings.TrimPrefix(addr, "["), "]")
	return net.JoinHostPort(host, defaultHotlinePort)
}

// bookmarkFileServerName is the name a bookmark file gives its server: the
// file's name, less a ".hbm" extension.
func bookmarkFileServerName(fileName string) string {
	if ext := path.Ext(fileName); strings.EqualFold(ext, hotlineBookmarkExtension) && len(ext) < len(fileName) {
		return strings.TrimSuffix(fileName, ext)
	}
	return fileName
}

// sameBookmarkServer reports whether two bookmarks reach the same account on
// the same server.
func sameBookmarkServer(a, b Bookmark) bool {
	return strings.EqualFold(bookmarkAddress(a.Addr), bookmarkAddress(b.Addr)) &&
		a.Login == b.Login && a.TLS == b.TLS
}
