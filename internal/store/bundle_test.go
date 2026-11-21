package store

import "testing"

func TestCombineHelpers(t *testing.T) {
	for _, c := range []struct {
		titles []string
		dir    string
		want   string
	}{
		{[]string{"Dragon Saga 01", "Dragon Saga 02"}, "x", "Dragon Saga"},
		{[]string{"Dragon Saga - Chapter 1", "Dragon Saga - Chapter 12"}, "x", "Dragon Saga"},
		{[]string{"Start", "End"}, "Fanfic/My Story", "My Story"},
		{[]string{"01", "02"}, ".", "01"},
	} {
		if got := suggestTitle(c.titles, c.dir); got != c.want {
			t.Errorf("suggestTitle(%q) = %q, want %q", c.titles, got, c.want)
		}
	}
	if !naturalLess("ch 2.txt", "ch 10.txt") || naturalLess("ch 10", "ch 2") || !naturalLess("a", "b") || !naturalLess("ch 02", "ch 3") {
		t.Error("naturalLess")
	}
	if got := PartTitle("x/03 - The Storm.txt"); got != "The Storm" {
		t.Errorf("PartTitle: %q", got)
	}
	if got := PartTitle("x/Chapter_3.txt"); got != "Chapter 3" {
		t.Errorf("PartTitle: %q", got)
	}
	if got := bundleRel("A/B/c.txt", "My/Book"); got != "A/B/My-Book.txt" {
		t.Errorf("bundleRel: %q", got)
	}
}
