package meta

import "testing"

func TestWordCounter(t *testing.T) {
	cases := []struct {
		in     string
		markup bool
		want   int
	}{
		{"Hello, world! It's 2026.", false, 4},
		{"<html><head><title>No</title><style>p{}</style></head><body><p>One&nbsp;two <b>three</b></p><script/>four</body></html>", true, 4},
		{"<fb:binary id='x'>QUJDRA==</fb:binary><p>déjà vu</p>", true, 2},
		{"<description><title-info>Meta</title-info></description><p>东京 text</p>", true, 3},
	}
	for _, c := range cases {
		w := &wordCounter{markup: c.markup}
		// Feed one byte at a time to exercise chunk boundaries.
		for i := 0; i < len(c.in); i++ {
			w.Write([]byte{c.in[i]})
		}
		if w.words != c.want {
			t.Errorf("%q: %d words, want %d", c.in, w.words, c.want)
		}
	}
}
