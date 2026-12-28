package cache

import (
	"context"
	"errors"
	"sort"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"github.com/redis/go-redis/v9"
)

// Only names and their transliterations are cached locally. Always read the
// selected IDs, prices, stock and sale status through the normal Redis path.
const nameRevision = "hospital:drug:name_revision"
const maxMatches = 20

type nameCatalog struct {
	revision string
	entries  []searchName
}

type searchName struct {
	name, normalized, full, initials string
}

func normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r == 'ü' {
			return 'v'
		}
		return r
	}, strings.ToLower(s))
}

func indexName(name string) searchName {
	key := normalize(name)
	args := pinyin.NewArgs()
	args.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
	var full, initials strings.Builder
	for _, syllable := range pinyin.LazyPinyin(key, args) {
		full.WriteString(syllable)
		for _, r := range syllable {
			initials.WriteRune(r)
			break
		}
	}
	return searchName{name, key, full.String(), initials.String()}
}

func (m *Mirror) catalog(ctx context.Context) (*nameCatalog, error) {
	revision, err := m.r.Get(ctx, nameRevision).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	if current := m.names.Load(); revision != "" && current != nil && current.revision == revision {
		return current, nil
	}
	names, err := m.r.HKeys(ctx, index).Result()
	if err != nil {
		return nil, err
	}
	next := &nameCatalog{revision: revision, entries: make([]searchName, 0, len(names))}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		next.entries = append(next.entries, indexName(name))
	}
	m.names.Store(next)
	return next, nil
}

func (entry searchName) rank(term string) int {
	switch {
	case entry.normalized == term:
		return 0
	case entry.full == term || entry.initials == term:
		return 1
	case strings.HasPrefix(entry.normalized, term):
		return 2
	case strings.HasPrefix(entry.full, term) || strings.HasPrefix(entry.initials, term):
		return 3
	case strings.Contains(entry.normalized, term):
		return 4
	case strings.Contains(entry.full, term) || strings.Contains(entry.initials, term):
		return 5
	default:
		return 6
	}
}

func (c *nameCatalog) match(terms []string) []string {
	keys := make([]string, len(terms))
	for i, t := range terms {
		keys[i] = normalize(t)
	}
	type hit struct {
		name       string
		rank, term int
	}
	var hits []hit
	for _, entry := range c.entries {
		best := hit{name: entry.name, rank: 6}
		for i, term := range keys {
			if rank := entry.rank(term); rank < best.rank {
				best.rank, best.term = rank, i
			}
		}
		if best.rank < 6 {
			hits = append(hits, best)
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.term != b.term {
			return a.term < b.term
		}
		return a.name < b.name
	})
	result := make([]string, min(maxMatches, len(hits)))
	for i := range result {
		result[i] = hits[i].name
	}
	return result
}
