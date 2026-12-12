package lyrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ytmusic/internal/buildinfo"
	"ytmusic/internal/testhttp"
	"ytmusic/internal/throttle"
)

func init() { limiter = throttle.New(0) }

func TestFetch(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantSynced string
		wantPlain  string
		wantErr    bool
	}{
		{
			name:   "synced and plain lyrics",
			status: http.StatusOK,
			body: `{
				"syncedLyrics": "[00:12.00]Hello world",
				"plainLyrics": "Hello world"
			}`,
			wantSynced: "[00:12.00]Hello world",
			wantPlain:  "Hello world",
		},
		{
			name:   "plain only",
			status: http.StatusOK,
			body: `{
				"syncedLyrics": "",
				"plainLyrics": "Just plain text"
			}`,
			wantPlain: "Just plain text",
		},
		{
			name:   "no lyrics",
			status: http.StatusOK,
			body:   `{"syncedLyrics": "", "plainLyrics": ""}`,
		},
		{
			name:   "not found",
			status: http.StatusNotFound,
			body:   `{"code":404,"name":"NotFoundError","message":"Failed to find specified track"}`,
		},
		{
			name:    "server error",
			status:  http.StatusInternalServerError,
			body:    `internal server error`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("User-Agent") != buildinfo.UserAgent() {
					t.Errorf("unexpected User-Agent: %s", r.Header.Get("User-Agent"))
				}
				w.WriteHeader(tt.status)
				if _, err := w.Write([]byte(tt.body)); err != nil {
					t.Errorf("writing fake response: %v", err)
				}
			}))
			defer srv.Close()

			c := newTestClient(srv.URL)

			result, err := c.Fetch(t.Context(), Query{Artist: "Artist", Title: "Title", Album: "Album"})
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Synced != tt.wantSynced {
				t.Errorf("Synced = %q, want %q", result.Synced, tt.wantSynced)
			}
			if result.Plain != tt.wantPlain {
				t.Errorf("Plain = %q, want %q", result.Plain, tt.wantPlain)
			}
		})
	}
}

func newTestClient(url string) *Client {
	c := NewClient(5*time.Second, strings.EqualFold)
	c.baseURL = url
	return c
}

func TestFetchQueryParams(t *testing.T) {
	tests := []struct {
		name         string
		duration     time.Duration
		wantDuration string
	}{
		{name: "length known", duration: 243400 * time.Millisecond, wantDuration: "243"},
		{name: "length unknown", wantDuration: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/get" {
					t.Errorf("path = %q, want /get", r.URL.Path)
				}
				q := r.URL.Query()
				for key, want := range map[string]string{
					"artist_name": "The Beatles", "track_name": "Let It Be", "album_name": "Let It Be", "duration": tt.wantDuration,
				} {
					if got := q.Get(key); got != want {
						t.Errorf("%s = %q, want %q", key, got, want)
					}
				}
				testhttp.JSON(t, w, apiResponse{PlainLyrics: "words"})
			}))
			defer srv.Close()

			q := Query{Artist: "The Beatles", Title: "Let It Be", Album: "Let It Be", Duration: tt.duration}
			if _, err := newTestClient(srv.URL).Fetch(t.Context(), q); err != nil {
				t.Fatalf("Fetch: %v", err)
			}
		})
	}
}

// What /api/get misses (another album name, a featured artist in the tag) /api/search often has.
func TestFetchFallsBackToSearch(t *testing.T) {
	const fileLength = 262900 * time.Millisecond

	tests := []struct {
		name       string
		records    []apiResponse
		wantSynced string
		wantPlain  string
	}{
		{
			name: "synced of the same length",
			records: []apiResponse{
				{TrackName: "Fall", Duration: 263.5, SyncedLyrics: "[00:01.00]right", PlainLyrics: "right"},
			},
			wantSynced: "[00:01.00]right", wantPlain: "right",
		},
		{
			name: "another title, another length and an empty record lose",
			records: []apiResponse{
				{TrackName: "Falling", Duration: 262.9, SyncedLyrics: "[00:01.00]other song"},
				{TrackName: "Fall", Duration: 266.0, SyncedLyrics: "[00:01.00]other version"},
				{TrackName: "Fall", Duration: 262.9},
			},
		},
		{
			name: "synced beats a closer plain",
			records: []apiResponse{
				{TrackName: "Fall", Duration: 262.9, PlainLyrics: "plain"},
				{TrackName: "Fall", Duration: 264.5, SyncedLyrics: "[00:01.00]synced", PlainLyrics: "synced"},
			},
			wantSynced: "[00:01.00]synced", wantPlain: "synced",
		},
		{
			name: "closest length among synced",
			records: []apiResponse{
				{TrackName: "Fall", Duration: 261.0, SyncedLyrics: "[00:01.00]far"},
				{TrackName: "Fall", Duration: 263.0, SyncedLyrics: "[00:01.00]near"},
			},
			wantSynced: "[00:01.00]near",
		},
		{
			name: "plain when nothing is synced",
			records: []apiResponse{
				{TrackName: "Fall", Duration: 262.0, PlainLyrics: "plain"},
			},
			wantPlain: "plain",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/get":
					w.WriteHeader(http.StatusNotFound)
				case "/search":
					q := r.URL.Query()
					if got := q.Get("track_name"); got != "Fall" {
						t.Errorf("track_name = %q, want Fall", got)
					}
					if got := q.Get("artist_name"); got != "Eminem" {
						t.Errorf("artist_name = %q, want the first artist alone", got)
					}
					testhttp.JSON(t, w, tt.records)
				default:
					t.Errorf("unexpected path %q", r.URL.Path)
				}
			}))
			defer srv.Close()

			q := Query{Artist: "Eminem feat. Justin Vernon", Title: "Fall", Album: "Curtain Call 2", Duration: fileLength}
			result, err := newTestClient(srv.URL).Fetch(t.Context(), q)
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if result.Synced != tt.wantSynced || result.Plain != tt.wantPlain {
				t.Errorf("got synced %q plain %q, want synced %q plain %q", result.Synced, result.Plain, tt.wantSynced, tt.wantPlain)
			}
		})
	}
}

// Without the file's length no search result can be told from another version of the song.
func TestFetchDoesNotSearchWithoutLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/get" {
			t.Errorf("unexpected request to %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	result, err := newTestClient(srv.URL).Fetch(t.Context(), Query{Artist: "Eminem", Title: "Fall"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result != (Result{}) {
		t.Errorf("got %+v, want nothing", result)
	}
}

func TestLeadArtist(t *testing.T) {
	for in, want := range map[string]string{
		"Eminem":                       "Eminem",
		"Eminem feat. Dido":            "Eminem",
		"Eminem featuring RBX":         "Eminem",
		"Eminem ft. Rihanna":           "Eminem",
		"Eminem with Snoop Dogg":       "Eminem",
		"Eminem, Dr. Dre":              "Eminem",
		"Bad Meets Evil & Bruno Mars":  "Bad Meets Evil",
		"Obie Trice, 50 Cent, Eminem":  "Obie Trice",
		"  MACHETE CREW, Lazza, Salmo": "MACHETE CREW",
	} {
		if got := leadArtist(in); got != want {
			t.Errorf("leadArtist(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFetchRetriesWhenOverloaded(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		testhttp.JSON(t, w, apiResponse{PlainLyrics: "Hello world"})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)

	result, err := c.Fetch(t.Context(), Query{Artist: "Artist", Title: "Title", Album: "Album"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.Plain != "Hello world" {
		t.Errorf("Plain = %q, want %q", result.Plain, "Hello world")
	}
}

func TestClientsShareOneThrottle(t *testing.T) {
	a, b := NewClient(time.Second, strings.EqualFold), NewClient(time.Second, strings.EqualFold)
	if a.api.Throttle == nil || a.api.Throttle != b.api.Throttle {
		t.Error("concurrent jobs must split one rate")
	}
}
