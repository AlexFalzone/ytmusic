package lyrics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ytmusic/internal/httpjson"
	"ytmusic/internal/throttle"
)

type Result struct {
	Synced string // LRC
	Plain  string
}

// What a file says about its song. Duration zero means unknown.
type Query struct {
	Artist   string
	Title    string
	Album    string
	Duration time.Duration
}

type Client struct {
	api     *httpjson.Client
	baseURL string
	// Whether a search result names the file's song: LRCLib's search matches loosely.
	sameTitle func(a, b string) bool
}

// LRCLib publishes no limit; with three workers and no spacing it answered 429.
const requestInterval = 500 * time.Millisecond

// Shared by every client: concurrent runs come from one address.
var limiter = throttle.New(requestInterval)

// LRCLib's own tolerance in /api/get, applied to search results too.
const maxLengthDelta = 2 * time.Second

func NewClient(timeout time.Duration, sameTitle func(a, b string) bool) *Client {
	return &Client{
		api:       &httpjson.Client{HTTP: &http.Client{Timeout: timeout}, Throttle: limiter, Retries: 2},
		baseURL:   "https://lrclib.net/api",
		sameTitle: sameTitle,
	}
}

// Not found is an empty Result, not an error.
func (c *Client) Fetch(ctx context.Context, q Query) (Result, error) {
	rec, found, err := c.get(ctx, q)
	if err != nil {
		return Result{}, err
	}
	if found {
		return rec.result(), nil
	}
	// Without the file's length a search result could be another version of the song.
	if q.Duration <= 0 {
		return Result{}, nil
	}
	return c.search(ctx, q)
}

func (c *Client) get(ctx context.Context, q Query) (apiResponse, bool, error) {
	params := url.Values{}
	params.Set("artist_name", q.Artist)
	params.Set("track_name", q.Title)
	params.Set("album_name", q.Album)
	if q.Duration > 0 {
		params.Set("duration", strconv.Itoa(int(q.Duration.Round(time.Second).Seconds())))
	}

	var rec apiResponse
	err := c.api.Get(ctx, c.baseURL+"/get?"+params.Encode(), nil, &rec)
	if se, ok := errors.AsType[*httpjson.StatusError](err); ok && se.Code == http.StatusNotFound {
		return apiResponse{}, false, nil
	}
	if err != nil {
		return apiResponse{}, false, fmt.Errorf("lrclib: %w", err)
	}
	return rec, true, nil
}

// By the first artist alone: a tag listing every featured name finds nothing.
func (c *Client) search(ctx context.Context, q Query) (Result, error) {
	params := url.Values{}
	params.Set("track_name", q.Title)
	params.Set("artist_name", leadArtist(q.Artist))

	var recs []apiResponse
	if err := c.api.Get(ctx, c.baseURL+"/search?"+params.Encode(), nil, &recs); err != nil {
		return Result{}, fmt.Errorf("lrclib search: %w", err)
	}

	recs = slices.DeleteFunc(recs, func(r apiResponse) bool {
		return r.result() == Result{} || r.lengthDelta(q.Duration) > maxLengthDelta || !c.sameTitle(r.TrackName, q.Title)
	})
	if len(recs) == 0 {
		return Result{}, nil
	}
	best := slices.MinFunc(recs, func(a, b apiResponse) int {
		if aSynced, bSynced := a.SyncedLyrics != "", b.SyncedLyrics != ""; aSynced != bSynced {
			if aSynced {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.lengthDelta(q.Duration), b.lengthDelta(q.Duration))
	})
	return best.result(), nil
}

var artistSeparator = regexp.MustCompile(`(?i)\s*,\s*|\s+(?:&|feat\.?|ft\.?|featuring|with)\s+`)

func leadArtist(artist string) string {
	artist = strings.TrimSpace(artist)
	if loc := artistSeparator.FindStringIndex(artist); loc != nil && loc[0] > 0 {
		return artist[:loc[0]]
	}
	return artist
}

type apiResponse struct {
	TrackName    string  `json:"trackName"`
	Duration     float64 `json:"duration"` // seconds
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

func (r apiResponse) result() Result {
	return Result{Synced: r.SyncedLyrics, Plain: r.PlainLyrics}
}

func (r apiResponse) lengthDelta(file time.Duration) time.Duration {
	d := time.Duration(r.Duration*float64(time.Second)) - file
	return max(d, -d)
}
