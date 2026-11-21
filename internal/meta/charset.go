package meta

import (
	"io"
	"net/url"

	"golang.org/x/text/encoding/htmlindex"
)

func charsetReader(label string, r io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(label)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(r), nil
}

func urlPathUnescape(s string) (string, error) { return url.PathUnescape(s) }
