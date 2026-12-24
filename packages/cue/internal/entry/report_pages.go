package entry

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	reportPagePrefix   = "page:"
	reportPageLifetime = time.Hour
)

type reportPages struct {
	getenv func(string) string
	now    func() time.Time
}

type reportCollection struct {
	Fields json.RawMessage   `json:"fields,omitempty"`
	Values []json.RawMessage `json:"values"`
}

type reportSnapshot struct {
	project.Identity
	Root        []byte                   `json:"root"`
	ExpiresAt   int64                    `json:"expires_at"`
	Budget      int                      `json:"budget"`
	Collections map[int]reportCollection `json:"collections"`
}

type reportPage struct {
	Fields    json.RawMessage    `json:"fields,omitempty"`
	Rows      *[]json.RawMessage `json:"rows,omitempty"`
	Items     *[]json.RawMessage `json:"items,omitempty"`
	Total     int                `json:"total"`
	Omitted   int                `json:"omitted"`
	Next      string             `json:"next,omitempty"`
	ExpiresAt int64              `json:"expires_at,omitempty"`
}

type reportPageReceipt struct {
	project.Identity
	reportPage
}

func (c reportCollection) page(ref string, start, end int, expiry int64) reportPage {
	values := c.Values[start:end]
	p := reportPage{Fields: c.Fields, Total: len(c.Values), Omitted: len(c.Values) - end}
	if c.Fields != nil {
		p.Rows = &values
	} else {
		p.Items = &values
	}
	if p.Omitted > 0 {
		p.Next = ref + ":" + strconv.Itoa(end)
		p.ExpiresAt = expiry
	}
	return p
}

// largestReportPage chooses the largest prefix that fits. Check the entire
// collection first, since its final page omits the continuation metadata.
func largestReportPage(c reportCollection, ref string, start, budget int, expiry int64, wrap func(reportPage) any) (json.RawMessage, int) {
	encode := func(end int) json.RawMessage {
		page := wrap(c.page(ref, start, end, expiry))
		value, _ := json.Marshal(page)
		if len(value)+1 > budget {
			return nil
		}
		return value
	}
	end, size := start, 1 // Include the newline, even before page metadata.
	for ; end < len(c.Values); end++ {
		size += len(c.Values[end]) + 1
		if size-1 > budget {
			break
		}
	}
	if end == len(c.Values) {
		if value := encode(end); value != nil {
			return value, end
		}
	}
	var best json.RawMessage
	bestEnd := start
	for low, high := start+1, min(end, len(c.Values)-1); low <= high; {
		middle := low + (high-low)/2
		if value := encode(middle); value != nil {
			best, bestEnd, low = value, middle, middle+1
		} else {
			high = middle - 1
		}
	}
	return best, bestEnd
}

func (h reportPages) cacheDir() string {
	return cueCacheDir(h.getenv, "report-pages-v1")
}

func (h reportPages) save(id string, snapshot reportSnapshot, deadline time.Time) *commandError {
	cache := h.cacheDir()
	if cache == "" || os.MkdirAll(cache, 0o700) != nil {
		return reportStoreError()
	}
	file, err := os.CreateTemp(cache, ".report-*")
	if err != nil {
		return reportStoreError()
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(snapshot)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return reportStoreError()
	}
	if err := hosted.CheckDeadline(deadline); err != nil {
		return scriptError(err)
	}
	path := filepath.Join(cache, id+".json")
	if err := os.Rename(file.Name(), path); err != nil {
		return reportStoreError()
	}
	if err := hosted.CheckDeadline(deadline); err != nil {
		os.Remove(path)
		return scriptError(err)
	}
	return nil
}

func reportStoreError() *commandError {
	return &commandError{Code: "REPORT_PAGE_STORE_FAILED", Message: "Cue could not retain the report snapshot.",
		Hint: "Set XDG_CACHE_HOME to an absolute writable directory or narrow the query."}
}

func (h reportPages) show(p *project.Project, ref string, limits hosted.Limits) (any, *commandError) {
	deadline := time.Now().Add(time.Duration(limits.TimeMS) * time.Millisecond)
	invalid := &commandError{Code: "INVALID_REPORT_PAGE", Subject: ref, Message: "The report page is unknown in this project.",
		Hint: "Open the originating project and use its report's next reference, or rerun the original query."}
	parts := strings.Split(strings.TrimPrefix(ref, reportPagePrefix), ":")
	if len(parts) != 3 || !cacheTokenID.MatchString(parts[0]) {
		return nil, invalid
	}
	report, reportErr := strconv.Atoi(parts[1])
	offset, offsetErr := strconv.Atoi(parts[2])
	cache := h.cacheDir()
	if reportErr != nil || offsetErr != nil || report < 0 || offset <= 0 || cache == "" {
		return nil, invalid
	}
	file, err := os.Open(filepath.Join(cache, parts[0]+".json"))
	if err != nil {
		return nil, invalid
	}
	defer file.Close()
	var snapshot reportSnapshot
	if err := json.NewDecoder(io.LimitReader(file, 2*hosted.SnapshotBytes)).Decode(&snapshot); err != nil ||
		string(snapshot.Root) != p.RootPath() {
		return nil, invalid
	}
	if snapshot.Project != p.ID() {
		return nil, invalid
	}
	if h.now().UnixMilli() >= snapshot.ExpiresAt {
		return nil, &commandError{Code: "REPORT_PAGE_EXPIRED", Subject: ref, Message: "The report page has expired.",
			Hint: "Rerun the original query to obtain a fresh report."}
	}
	c, ok := snapshot.Collections[report]
	if !ok || offset >= len(c.Values) {
		return nil, invalid
	}
	base := reportPagePrefix + parts[0] + ":" + strconv.Itoa(report)
	wrap := func(page reportPage) any { return reportPageReceipt{snapshot.Identity, page} }
	value, _ := largestReportPage(c, base, offset, min(snapshot.Budget, limits.ResultBytes), snapshot.ExpiresAt, wrap)
	if err := hosted.CheckDeadline(deadline); err != nil {
		return nil, scriptError(err)
	}
	if value == nil {
		return nil, scriptError(hosted.LimitError("result_bytes"))
	}
	return value, nil
}
