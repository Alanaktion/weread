package meta

import (
	"archive/zip"
	"errors"
	"github.com/Alanaktion/weread/internal/comic"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// ReadCover extracts an embedded cover image located by CoverRef during the
// scan. It returns the raw bytes and a MIME type; nothing is decoded or
// resized.
func ReadCover(path, format, ref string) ([]byte, string, error) {
	if ref == "" {
		return nil, "", os.ErrNotExist
	}
	var (
		data  []byte
		ctype string
		err   error
	)
	switch format {
	case "epub":
		var z *zip.ReadCloser
		if z, err = zip.OpenReader(path); err != nil {
			return nil, "", err
		}
		defer z.Close()
		var rc io.ReadCloser
		var f *zip.File
		if rc, f, err = openZipEntry(&z.Reader, ref); err != nil {
			return nil, "", os.ErrNotExist
		}
		defer rc.Close()
		if f.UncompressedSize64 > maxCoverSize {
			return nil, "", errors.New("cover too large")
		}
		data, err = io.ReadAll(io.LimitReader(rc, maxCoverSize))
	case "fb2":
		var f *os.File
		if f, err = os.Open(path); err != nil {
			return nil, "", err
		}
		defer f.Close()
		data, ctype, err = readFB2Binary(io.LimitReader(f, 200<<20), ref)
	case "mobi", "azw3":
		var f *os.File
		if f, err = os.Open(path); err != nil {
			return nil, "", err
		}
		defer f.Close()
		var p *pdb
		if p, err = openPDB(f); err != nil {
			return nil, "", err
		}
		i, _ := strconv.Atoi(ref)
		data, err = p.record(i)
	case "cbz", "cbr", "imgdir":
		return comic.ReadPage(path, format, ref)
	default:
		return nil, "", os.ErrNotExist
	}
	if err != nil {
		return nil, "", err
	}
	// Trust the bytes over declared types; refuse anything that isn't an image.
	if sniffed := http.DetectContentType(data); strings.HasPrefix(sniffed, "image/") {
		ctype = sniffed
	} else if !strings.HasPrefix(ctype, "image/svg") {
		return nil, "", errors.New("cover is not an image")
	}
	return data, ctype, nil
}
