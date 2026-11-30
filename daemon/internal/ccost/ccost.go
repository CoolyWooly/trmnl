// Package ccost estimates Claude Code spend from the local session logs
// (~/.claude/projects/**/*.jsonl) at Anthropic API list prices.
package ccost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Price per million tokens. Cache writes are 1.25x (5 min) and 2x (1 h) of input.
type price struct{ in, out, cacheRead float64 }

// Prefix -> price; longest matching prefix wins. Source: Anthropic API pricing (Nov 2026).
var prices = map[string]price{
	"claude-fable-5-2":  {8, 40, 0.20},
	"claude-mythos-5-2": {8, 40, 0.20},
	"claude-fable-5-1":  {10, 50, 0.25},
	"claude-mythos-5-1": {10, 50, 0.25},
	"claude-fable-5":    {10, 50, 1.00},
	"claude-mythos-5":   {10, 50, 1.00},
	"claude-opus-5-5":   {4, 20, 0.20},
	"claude-opus-5":     {5, 25, 0.50},
	"claude-opus-4-8":   {5, 25, 0.50},
	"claude-opus-4-7":   {5, 25, 0.50},
	"claude-opus-4-6":   {5, 25, 0.50},
	"claude-opus-4-5":   {5, 25, 0.50},
	"claude-opus-4-1":   {15, 75, 1.50},
	"claude-opus-4-":    {15, 75, 1.50},
	"claude-sonnet-5-5": {2, 10, 0.10},
	"claude-sonnet-5":   {2, 10, 0.20},
	"claude-sonnet-4":   {3, 15, 0.30},
	"claude-3-7-sonnet": {3, 15, 0.30},
	"claude-haiku-5-5":  {0.10, 0.50, 0.01},
	"claude-haiku-4-5":  {1, 5, 0.10},
	"claude-3-5-haiku":  {0.80, 4, 0.08},
}

var prefixes = func() []string {
	p := make([]string, 0, len(prices))
	for k := range prices {
		p = append(p, k)
	}
	sort.Slice(p, func(i, j int) bool { return len(p[i]) > len(p[j]) })
	return p
}()

func lookup(model string) (price, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(model, p) {
			return prices[p], true
		}
	}
	return price{}, false
}

type usage struct {
	Input         float64 `json:"input_tokens"`
	Output        float64 `json:"output_tokens"`
	CacheCreate   float64 `json:"cache_creation_input_tokens"`
	CacheRead     float64 `json:"cache_read_input_tokens"`
	Speed         string  `json:"speed"`
	CacheCreation *struct {
		M5 float64 `json:"ephemeral_5m_input_tokens"`
		H1 float64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

type line struct {
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"requestId"`
	CostUSD   *float64  `json:"costUSD"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *usage `json:"usage"`
	} `json:"message"`
}

func cost(model string, u *usage) float64 {
	p, ok := lookup(model)
	if !ok {
		return 0
	}
	prompt := u.Input + u.CacheCreate + u.CacheRead
	if strings.HasPrefix(model, "claude-haiku-5-5") && prompt > 100_000 {
		p = price{0.50, 2.50, 0.05} // long-prompt rate
	}
	w5, w1 := u.CacheCreate, 0.0
	if u.CacheCreation != nil && u.CacheCreation.M5+u.CacheCreation.H1 > 0 {
		w5, w1 = u.CacheCreation.M5, u.CacheCreation.H1
	}
	c := u.Input*p.in + u.Output*p.out + u.CacheRead*p.cacheRead + w5*p.in*1.25 + w1*p.in*2
	if u.Speed == "fast" {
		c *= 2
	}
	return c / 1e6
}

type Summary struct {
	Today, Week, Month float64
	Daily              [14]float64 // last 14 days, oldest first; Daily[13] = today
	Computed           time.Time
}

// Compute scans the logs. Only files touched since the start of the
// month (or 14 days ago, whichever is earlier) are read.
func Compute(dir string, now time.Time) (*Summary, error) {
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	weekStart := today.AddDate(0, 0, -6)
	histStart := today.AddDate(0, 0, -13)
	since := monthStart
	if histStart.Before(since) {
		since = histStart
	}

	s := &Summary{Computed: now}
	seen := map[string]bool{}
	marker := []byte(`"usage"`)

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		if info, err := d.Info(); err != nil || info.ModTime().Before(since) {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			b := sc.Bytes()
			if !bytes.Contains(b, marker) {
				continue
			}
			var l line
			if json.Unmarshal(b, &l) != nil || l.Message.Usage == nil || l.Timestamp.IsZero() {
				continue
			}
			if key := l.Message.ID + "|" + l.RequestID; l.Message.ID != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			var c float64
			if l.CostUSD != nil {
				c = *l.CostUSD
			} else {
				c = cost(l.Message.Model, l.Message.Usage)
			}
			t := l.Timestamp.In(loc)
			if !t.Before(today) {
				s.Today += c
			}
			if !t.Before(weekStart) {
				s.Week += c
			}
			if !t.Before(monthStart) {
				s.Month += c
			}
			if !t.Before(histStart) {
				day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
				if i := int(day.Sub(histStart).Hours()/24 + 0.5); i >= 0 && i < 14 {
					s.Daily[i] += c
				}
			}
		}
		return nil
	})
	return s, err
}
