package config

import "testing"

func TestLibraries(t *testing.T) {
	c, err := Load([]string{"-library", "/books", "-library", "manga=/srv/manga", "-library", "Comic=/c=d"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Library{{"/books", "", ""}, {"/srv/manga", "manga", ""}, {"/c=d", "comics", ""}}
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
	for in, want := range map[string]Library{
		"Books 2=/b2":        {"/b2", "books", "Books 2"},
		"Light novels=/ln":   {"/ln", "", "Light novels"},
		"Weekly (manga)=/w":  {"/w", "manga", "Weekly"},
		"Old Manga = /old":   {"/old", "manga", "Old Manga"},
		"Scans (unknown)=/s": {"/s", "", "Scans (unknown)"},
	} {
		got, err := ParseLibrary(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v, want %+v", in, got, want)
		}
	}
}
