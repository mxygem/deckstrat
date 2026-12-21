package tcgdex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// A snapshot is a directory of TCGdex responses laid out like the API:
//
//	series/<id>.json   a series and its sets
//	sets/<id>.json     a set and its card list
//	cards/<id>.json    a card
//	sets.json          every set in the snapshot, with its abbreviation
//	cards.json         every card in the snapshot, brief
//
// Snapshot writes one, and Mirror serves it, so every command can run
// with no network.

// indexCard is one cards.json entry: enough to answer a name search.
type indexCard struct {
	ID      string `json:"id"`
	LocalID string `json:"localId"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	SetID   string `json:"setId"`
}

// indexSet is one sets.json entry.
type indexSet struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Abbreviation struct {
		Official string `json:"official"`
	} `json:"abbreviation"`
}

// Snapshot copies the given series, their sets and every card in them
// into dir. It fetches through c, so c needs network access. progress,
// if not nil, is called after each card.
func Snapshot(ctx context.Context, c *Client, dir string, series []string, progress func(done, total int)) error {
	var sets []indexSet
	var setIDs []string
	for _, s := range series {
		raw, err := c.getRaw(ctx, "/series/"+url.PathEscape(s), nil)
		if err != nil {
			return fmt.Errorf("series %s: %w", s, err)
		}
		if err := writeFile(dir, filepath.Join("series", s+".json"), raw); err != nil {
			return err
		}
		var sr struct {
			Sets []struct {
				ID string `json:"id"`
			} `json:"sets"`
		}
		if err := json.Unmarshal(raw, &sr); err != nil {
			return fmt.Errorf("series %s: %w", s, err)
		}
		for _, set := range sr.Sets {
			setIDs = append(setIDs, set.ID)
		}
	}

	var cardIDs []string
	setOf := map[string]string{}
	for _, id := range setIDs {
		raw, err := c.getRaw(ctx, "/sets/"+url.PathEscape(id), nil)
		if err != nil {
			return fmt.Errorf("set %s: %w", id, err)
		}
		if err := writeFile(dir, filepath.Join("sets", id+".json"), raw); err != nil {
			return err
		}
		var is indexSet
		var s apiSet
		if err := json.Unmarshal(raw, &is); err != nil {
			return fmt.Errorf("set %s: %w", id, err)
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("set %s: %w", id, err)
		}
		sets = append(sets, is)
		for _, card := range s.Cards {
			cardIDs = append(cardIDs, card.ID)
			setOf[card.ID] = id
		}
	}

	index := make([]indexCard, len(cardIDs))
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		done     int
	)
	jobs := make(chan int)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				id := cardIDs[i]
				raw, err := c.getRaw(ctx, "/cards/"+url.PathEscape(id), nil)
				if err == nil {
					err = writeFile(dir, filepath.Join("cards", id+".json"), raw)
				}
				var ic indexCard
				if err == nil {
					err = json.Unmarshal(raw, &ic)
				}
				mu.Lock()
				done++
				if err != nil && !IsNotFound(err) && firstErr == nil {
					firstErr = fmt.Errorf("card %s: %w", id, err)
				}
				if err == nil {
					ic.SetID = setOf[id]
					index[i] = ic
				}
				if progress != nil {
					progress(done, len(cardIDs))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range cardIDs {
		if ctx.Err() != nil {
			break
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	kept := index[:0]
	for _, ic := range index {
		if ic.ID != "" {
			kept = append(kept, ic)
		}
	}
	if err := writeJSON(dir, "cards.json", kept); err != nil {
		return err
	}
	return writeJSON(dir, "sets.json", sets)
}

func writeJSON(dir, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(dir, name, b)
}

func writeFile(dir, name string, b []byte) error {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// getRaw fetches a path and returns the body as sent.
func (c *Client) getRaw(ctx context.Context, path string, params url.Values) ([]byte, error) {
	var raw json.RawMessage
	if err := c.get(ctx, path, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Mirror is an http.RoundTripper that answers TCGdex requests from a
// snapshot directory and never touches the network. A request the
// snapshot cannot answer gets a 404, which the client reports as
// catalog.ErrNotFound.
type Mirror struct {
	Dir string

	once  sync.Once
	cards []indexCard
	sets  []indexSet
	err   error
}

func NewMirror(dir string) *Mirror { return &Mirror{Dir: dir} }

func (m *Mirror) load() error {
	m.once.Do(func() {
		if err := readJSON(filepath.Join(m.Dir, "cards.json"), &m.cards); err != nil {
			m.err = fmt.Errorf("offline card data in %s: %w (build it with: go run ./cmd/snapshot)", m.Dir, err)
			return
		}
		if err := readJSON(filepath.Join(m.Dir, "sets.json"), &m.sets); err != nil {
			m.err = fmt.Errorf("offline card data in %s: %w (build it with: go run ./cmd/snapshot)", m.Dir, err)
		}
	})
	return m.err
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (m *Mirror) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		return nil, fmt.Errorf("offline: %s %s not supported", req.Method, req.URL.Path)
	}
	if err := m.load(); err != nil {
		return nil, err
	}
	// The path starts with the API prefix, such as /v2/en; route on what
	// follows it.
	parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
	for i, p := range parts {
		if p == "cards" || p == "sets" || p == "series" {
			parts = parts[i:]
			break
		}
	}
	q := req.URL.Query()
	switch {
	case len(parts) == 1 && parts[0] == "cards":
		return jsonResponse(req, m.searchCards(q))
	case len(parts) == 2 && parts[0] == "cards":
		return m.file(req, filepath.Join("cards", parts[1]+".json"))
	case len(parts) == 2 && parts[0] == "series":
		return m.file(req, filepath.Join("series", parts[1]+".json"))
	case len(parts) == 1 && parts[0] == "sets":
		return jsonResponse(req, m.searchSets(q))
	case len(parts) == 2 && parts[0] == "sets":
		return m.file(req, filepath.Join("sets", parts[1]+".json"))
	case len(parts) == 3 && parts[0] == "sets":
		for _, c := range m.cards {
			if c.SetID == parts[1] && sameNumber(c.LocalID, parts[2]) {
				return m.file(req, filepath.Join("cards", c.ID+".json"))
			}
		}
	}
	return notFound(req), nil
}

// searchCards answers /cards like TCGdex: name=X matches names that
// contain X, name=eq:X matches the whole name, both ignoring case.
func (m *Mirror) searchCards(q url.Values) []apiBrief {
	name, exact := q.Get("name"), false
	if v, ok := strings.CutPrefix(name, "eq:"); ok {
		name, exact = v, true
	}
	name = strings.ToLower(name)
	setID := strings.TrimPrefix(q.Get("set.id"), "eq:")
	limit, _ := strconv.Atoi(q.Get("pagination:itemsPerPage"))

	out := []apiBrief{}
	for _, c := range m.cards {
		n := strings.ToLower(c.Name)
		switch {
		case setID != "" && c.SetID != setID:
			continue
		case exact && n != name:
			continue
		case !exact && !strings.Contains(n, name):
			continue
		}
		out = append(out, apiBrief{ID: c.ID, Name: c.Name, Image: c.Image})
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

// searchSets answers /sets, optionally filtered by
// abbreviation.official=eq:CODE.
func (m *Mirror) searchSets(q url.Values) []indexSet {
	code := strings.TrimPrefix(q.Get("abbreviation.official"), "eq:")
	out := []indexSet{}
	for _, s := range m.sets {
		if code == "" || strings.EqualFold(s.Abbreviation.Official, code) {
			out = append(out, s)
		}
	}
	return out
}

// sameNumber matches a collector number like the API: plain numbers may
// be unpadded ("7" finds "007"), other numbers must match exactly.
func sameNumber(localID, n string) bool {
	if localID == n {
		return true
	}
	a, errA := strconv.Atoi(localID)
	b, errB := strconv.Atoi(n)
	return errA == nil && errB == nil && a == b
}

func (m *Mirror) file(req *http.Request, name string) (*http.Response, error) {
	b, err := os.ReadFile(filepath.Join(m.Dir, name))
	if os.IsNotExist(err) {
		return notFound(req), nil
	}
	if err != nil {
		return nil, err
	}
	return response(req, http.StatusOK, b), nil
}

func jsonResponse(req *http.Request, v any) (*http.Response, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return response(req, http.StatusOK, b), nil
}

func notFound(req *http.Request) *http.Response {
	return response(req, http.StatusNotFound, []byte(`{"error":"not in offline card data"}`))
}

func response(req *http.Request, status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

// Transport returns a Mirror of offlineDir when it is set, and online
// otherwise. Commands use it so one setting switches them all offline.
func Transport(offlineDir string, online http.RoundTripper) http.RoundTripper {
	if offlineDir != "" {
		return NewMirror(offlineDir)
	}
	return online
}
