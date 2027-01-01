package book

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandWrittenNameMatchesWholeWords(t *testing.T) {
	b := Open(t.TempDir())
	if err := b.Init(); err != nil {
		t.Fatal(err)
	}
	secs := []Section{{ID: "s001", Blocks: []Block{{"p", "Also Alan came."}}}, {ID: "s002", Blocks: []Block{{"p", "Then Al's cart."}}}}
	if err := b.SaveSections(secs, Report{}); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveNotes("## Names\n- Al: the carter\n"); err != nil {
		t.Fatal(err)
	}
	names, err := b.Names()
	if err != nil || len(names) != 1 || names[0].Section != "s002" {
		t.Fatalf("%+v %v", names, err)
	}
}

func TestMetaKeepsEachKeyOnce(t *testing.T) {
	var m Meta
	if err := json.Unmarshal([]byte(`{"title":"T","cover_set":true,"mine":1}`), &m); err != nil {
		t.Fatal(err)
	}
	m.CoverSet = false
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "cover_set") || !strings.Contains(string(data), `"mine":1`) {
		t.Fatalf("%s", data)
	}
}

func TestFindNamesTheMatches(t *testing.T) {
	l := Library{Home: t.TempDir()}
	for _, name := range []string{"pg84", "pg85"} {
		b := Open(filepath.Join(l.Home, name))
		if err := b.Init(); err != nil {
			t.Fatal(err)
		}
		if err := b.SaveMeta(Meta{Title: name, Slug: name}); err != nil {
			t.Fatal(err)
		}
		if err := b.SaveSections([]Section{{ID: "s001"}}, Report{}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := l.Find("pg8", "")
	if err == nil || !strings.Contains(err.Error(), "pg84, pg85") {
		t.Fatal(err)
	}
}
