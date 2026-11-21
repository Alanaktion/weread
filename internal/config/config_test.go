package config

import "testing"

func TestLibraries(t *testing.T) {
	c, err := Load([]string{"-library", "/books", "-library", "manga=/srv/manga", "-library", "Comic=/c=d"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Library{{"/books", ""}, {"/srv/manga", "manga"}, {"/c=d", "comics"}}
	if len(c.Libraries) != len(want) {
		t.Fatalf("%+v", c.Libraries)
	}
	for i, w := range want {
		if c.Libraries[i] != w {
			t.Fatalf("library %d: %+v, want %+v", i, c.Libraries[i], w)
		}
	}
	// "=" in a plain path isn't a type.
	if l, _ := ParseLibrary("/srv/a=b"); l.Path != "/srv/a=b" || l.Type != "" {
		t.Fatalf("%+v", l)
	}
}
