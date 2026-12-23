package internal

import (
	"path"
	"strings"

	"github.com/jhalter/hotline"
)

// fileKind is a kind of file the files table tells apart. Terminals that
// draw pictures show its icon, and others its emoji.
type fileKind struct {
	emoji  string
	iconID int // the original client's icon for it
}

// The kinds of file the original client had an icon for. Those with no
// fitting emoji share the document's.
var (
	documentKind    = fileKind{"📄", 400}
	folderKind      = fileKind{"📁", 401}
	incompleteKind  = fileKind{"⏳", 402} // unfinished uploads
	stuffItKind     = fileKind{"📦", 403}
	textKind        = fileKind{"📝", 404}
	readOnlyKind    = fileKind{"📝", 405} // SimpleText read-only documents
	imageKind       = fileKind{"🎨", 406} // no variation selector: terminals disagree on its width
	applicationKind = fileKind{"📄", 407}
	bookmarkKind    = fileKind{"📄", 408} // Hotline's own files
	segmentKind     = fileKind{"📦", 409} // parts of a split StuffIt archive
	dropBoxKind     = fileKind{"📁", 421} // folders for uploads
	aliasKind       = fileKind{"📄", 422} // aliases to something missing
	diskImageKind   = fileKind{"💾", 423}
	soundKind       = fileKind{"🎵", 424}
	videoKind       = fileKind{"🎬", 425}
	zipKind         = fileKind{"📦", 426}
	flashKind       = fileKind{"📄", 427}
)

// kindOfFile returns a file's kind, by its name's extension when that is one
// it knows, otherwise by its type code. Servers that keep files on a modern
// file system make up type codes from a short list of extensions and call
// everything else text, so the extension is the better guide.
func kindOfFile(typeCode hotline.FourCC, name string) fileKind {
	if kind, ok := extensionKinds[strings.ToLower(path.Ext(name))]; ok {
		return kind
	}
	if kind, ok := typeCodeKinds[typeCode]; ok {
		return kind
	}
	return documentKind
}

// kindOfFolder returns a folder's kind. Like the original client, it goes by
// the name to tell which folders are for uploads.
func kindOfFolder(name string) fileKind {
	name = strings.ToLower(name)
	if strings.Contains(name, "upload") || strings.Contains(name, "drop box") {
		return dropBoxKind
	}
	return folderKind
}

// typeCodeKinds maps type codes to kinds: those the original client knew, and
// a few more.
var typeCodeKinds = map[hotline.FourCC]fileKind{
	"HTft": incompleteKind,
	"SITD": stuffItKind, "SIT!": stuffItKind, "SIT5": stuffItKind,
	"Seg1": segmentKind, "Seg2": segmentKind, "Seg3": segmentKind, "SegN": segmentKind,
	"ZIP ": zipKind, "Gzip": zipKind,
	"TEXT": textKind,
	"ttro": readOnlyKind,
	"PICT": imageKind, "JPEG": imageKind, "GIFf": imageKind, "8BPS": imageKind,
	"BMP ": imageKind, "BMPf": imageKind, "PNGf": imageKind, "TIFF": imageKind,
	"APPL": applicationKind, "DEXE": applicationKind,
	"HTbm": bookmarkKind, "HTtb": bookmarkKind, "HTss": bookmarkKind,
	"alis": aliasKind,
	"dImg": diskImageKind, "rohd": diskImageKind,
	"Mp3 ": soundKind, "MP3 ": soundKind, "mp3!": soundKind, "MPG3": soundKind,
	"SwaT": soundKind, "RAE ": soundKind, "AIFF": soundKind, "AIFC": soundKind,
	"WAVE": soundKind, "MiDi": soundKind, "sfil": soundKind,
	"MooV": videoKind, "MPEG": videoKind, "AVI ": videoKind, "VfW ": videoKind,
	"SWFL": flashKind,
}

// extensionKinds maps file name extensions to kinds.
var extensionKinds = map[string]fileKind{
	".png": imageKind, ".jpg": imageKind, ".jpeg": imageKind, ".gif": imageKind,
	".bmp": imageKind, ".tif": imageKind, ".tiff": imageKind, ".pict": imageKind,
	".pct": imageKind, ".webp": imageKind,
	".mp3": soundKind, ".aif": soundKind, ".aiff": soundKind, ".wav": soundKind,
	".m4a": soundKind, ".flac": soundKind, ".ogg": soundKind, ".mod": soundKind,
	".mid": soundKind, ".snd": soundKind,
	".mov": videoKind, ".mp4": videoKind, ".m4v": videoKind, ".mpg": videoKind,
	".mpeg": videoKind, ".avi": videoKind, ".mkv": videoKind,
	".sit": stuffItKind, ".sitx": stuffItKind, ".sea": stuffItKind,
	".cpt": stuffItKind, ".hqx": stuffItKind, ".bin": stuffItKind,
	".zip": zipKind, ".tgz": zipKind, ".gz": zipKind, ".tar": zipKind,
	".rar": zipKind, ".7z": zipKind,
	".img": diskImageKind, ".dmg": diskImageKind, ".iso": diskImageKind,
	".toast": diskImageKind, ".dsk": diskImageKind,
	".pdf": documentKind,
	".txt": textKind, ".md": textKind, ".nfo": textKind, ".rtf": textKind,
	".exe":                   applicationKind,
	".swf":                   flashKind,
	hotlineBookmarkExtension: bookmarkKind,
	".incomplete":            incompleteKind,
}
