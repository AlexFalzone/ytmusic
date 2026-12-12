package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ytmusic/internal/logger"
	"ytmusic/internal/lyrics"
	"ytmusic/internal/metadata"
	"ytmusic/internal/testaudio"

	"go.senan.xyz/taglib"
)

type fakeLyrics struct {
	byTitle map[string]lyrics.Result
	errFor  map[string]error
	mu      sync.Mutex
	asked   []string
	queries []lyrics.Query
}

func (f *fakeLyrics) Fetch(_ context.Context, q lyrics.Query) (lyrics.Result, error) {
	f.mu.Lock()
	f.asked = append(f.asked, q.Title)
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	return f.byTitle[q.Title], f.errFor[q.Title]
}

func trackFile(t *testing.T, dir, name string, tags map[string][]string) string {
	t.Helper()
	p := testaudio.MP3(t, dir, name, "0.1")
	if err := taglib.WriteTags(p, tags, 0); err != nil {
		t.Fatalf("tag %s: %v", p, err)
	}
	return p
}

func TestResolveLyrics(t *testing.T) {
	dir := t.TempDir()
	trackFile(t, dir, "synced.mp3", map[string][]string{taglib.Title: {"Synced"}, taglib.Artist: {"A"}})
	plain := trackFile(t, dir, "plain.mp3", map[string][]string{taglib.Title: {"Plain"}, taglib.Artist: {"A"}})
	trackFile(t, dir, "done.mp3", map[string][]string{taglib.Title: {"Done"}, taglib.Artist: {"A"}})
	trackFile(t, dir, "lonely.mp3", map[string][]string{taglib.Title: {"Lonely"}})
	doneLRC := filepath.Join(dir, "done.lrc")
	if err := os.WriteFile(doneLRC, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	f := &fakeLyrics{byTitle: map[string]lyrics.Result{
		"Synced": {Synced: "[00:01.00]la", Plain: "la"},
		"Plain":  {Plain: "words"},
		"Done":   {Synced: "[00:01.00]new"},
	}}
	if _, err := resolveLyrics(t.Context(), dir, logger.New(false), f); err != nil {
		t.Fatalf("resolveLyrics: %v", err)
	}

	if got, err := os.ReadFile(filepath.Join(dir, "synced.lrc")); err != nil || string(got) != "[00:01.00]la" {
		t.Errorf("synced.lrc = %q, %v; want the synced lyrics", got, err)
	}
	tags, err := taglib.ReadTags(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got := metadata.FirstTag(tags, taglib.Lyrics); got != "words" {
		t.Errorf("plain lyrics tag = %q, want %q", got, "words")
	}
	if got, err := os.ReadFile(doneLRC); err != nil || string(got) != "old" {
		t.Errorf("done.lrc = %q, %v; want it left alone", got, err)
	}
	if slices.Contains(f.asked, "Done") || slices.Contains(f.asked, "Lonely") {
		t.Errorf("asked for %v: a track with lyrics already, or without an artist, needs no lookup", f.asked)
	}
}

func TestResolveLyricsCountsWhatBecameOfEachFile(t *testing.T) {
	dir := t.TempDir()
	tags := func(title string) map[string][]string {
		return map[string][]string{taglib.Title: {title}, taglib.Artist: {"Artist"}}
	}
	trackFile(t, dir, "synced.mp3", tags("Synced"))
	trackFile(t, dir, "plain.mp3", tags("Plain"))
	trackFile(t, dir, "missing.mp3", tags("Missing"))
	trackFile(t, dir, "broken.mp3", tags("Broken"))
	trackFile(t, dir, "untitled.mp3", map[string][]string{taglib.Artist: {"Artist"}})

	report, err := resolveLyrics(t.Context(), dir, logger.New(false), &fakeLyrics{
		byTitle: map[string]lyrics.Result{"Synced": {Synced: "[00:01.00]la"}, "Plain": {Plain: "la"}},
		errFor:  map[string]error{"Broken": errors.New("HTTP 503")},
	})
	if err != nil {
		t.Fatalf("resolveLyrics: %v", err)
	}

	got := [5]int{report.Synced, report.Plain, report.NotFound, report.Failed, report.Skipped}
	if got != [5]int{1, 1, 1, 1, 1} {
		t.Errorf("synced, plain, not found, failed, skipped = %v, want one of each", got)
	}
	if !strings.Contains(report.failureSummary(), "HTTP 503") {
		t.Errorf("summary %q does not say why", report.failureSummary())
	}
}

func TestResolveLyricsRefusesAFolderThatIsNotThere(t *testing.T) {
	if _, err := resolveLyrics(t.Context(), filepath.Join(t.TempDir(), "typo"), logger.New(false), &fakeLyrics{}); err == nil {
		t.Error("want an error, not a run that reports success on nothing")
	}
}

func TestResolveLyricsAsksWithTheFileLength(t *testing.T) {
	dir := t.TempDir()
	p := testaudio.MP3(t, dir, "song.mp3", "2")
	if err := taglib.WriteTags(p, map[string][]string{
		taglib.Title: {"Song"}, taglib.Artist: {"Artist feat. Guest"}, taglib.Album: {"Album"},
	}, 0); err != nil {
		t.Fatal(err)
	}

	f := &fakeLyrics{}
	if _, err := resolveLyrics(t.Context(), dir, logger.New(false), f); err != nil {
		t.Fatalf("resolveLyrics: %v", err)
	}
	if len(f.queries) != 1 {
		t.Fatalf("queries = %+v, want one", f.queries)
	}
	q := f.queries[0]
	if q.Artist != "Artist feat. Guest" || q.Album != "Album" || q.Duration < 1500*time.Millisecond || q.Duration > 2500*time.Millisecond {
		t.Errorf("query = %+v, want the file's artist, album and a length of about 2 s", q)
	}
}

// The tag is repaired whether or not the file already has an .lrc: players that read only tags show it.
func TestResolveLyricsRepairsEmbeddedLyrics(t *testing.T) {
	dir := t.TempDir()
	withTag := func(name, title, text string) string {
		p := trackFile(t, dir, name+".mp3", map[string][]string{taglib.Title: {title}, taglib.Artist: {"A"}, taglib.Lyrics: {text}})
		if err := os.WriteFile(filepath.Join(dir, name+".lrc"), []byte("[00:01.00]la"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	genius := withTag("genius", "Song (radio edit)", "12 ContributorsSong Lyrics[Verse]\nline one\nYou might also likeline two12Embed")
	other := withTag("other", "Bitch", "151 ContributorsFavorite Bitch Lyrics[Intro]\nline one")
	instrumental := withTag("instrumental", "Business - Instrumental", "8 ContributorsBusiness (Instrumental) LyricsThis song is an instrumentalEmbed")
	own := withTag("own", "Mine", "my own words")

	report, err := resolveLyrics(t.Context(), dir, logger.New(false), &fakeLyrics{})
	if err != nil {
		t.Fatalf("resolveLyrics: %v", err)
	}

	lyricsTag := func(p string) ([]string, bool) {
		tags, err := taglib.ReadTags(p)
		if err != nil {
			t.Fatal(err)
		}
		v, ok := tags[taglib.Lyrics]
		return v, ok
	}
	if got, _ := lyricsTag(genius); !slices.Equal(got, []string{"[Verse]\nline one\nline two"}) {
		t.Errorf("genius lyrics = %q, want them cleaned", got)
	}
	for _, p := range []string{other, instrumental} {
		if got, ok := lyricsTag(p); ok {
			t.Errorf("%s still has lyrics %q", filepath.Base(p), got)
		}
	}
	if got, _ := lyricsTag(own); !slices.Equal(got, []string{"my own words"}) {
		t.Errorf("own lyrics = %q, want them untouched", got)
	}
	if report.Cleaned != 1 || report.Removed != 2 {
		t.Errorf("cleaned %d removed %d, want 1 and 2", report.Cleaned, report.Removed)
	}
}
