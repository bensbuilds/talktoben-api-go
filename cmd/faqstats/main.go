// Command faqstats ranks normalized chat questions from the JSONL log.
//
//	go run ./cmd/faqstats
//	go run ./cmd/faqstats -path data/chat-questions.jsonl -top 25
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"talktoben.ai/services/api/internal/qlog"
)

type row struct {
	Norm     string
	Count    int
	Example  string
	LastSeen string
}

func main() {
	path := flag.String("path", "data/chat-questions.jsonl", "chat question JSONL path")
	top := flag.Int("top", 40, "how many FAQ rows to print")
	flag.Parse()

	f, err := os.Open(*path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open %s: %v\n", *path, err)
		os.Exit(1)
	}
	defer func() { _ = f.Close() }()

	byNorm := map[string]*row{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	total := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry qlog.Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		norm := entry.Norm
		if norm == "" {
			norm = qlog.Normalize(entry.Question)
		}
		if norm == "" {
			continue
		}
		total++
		r := byNorm[norm]
		if r == nil {
			r = &row{Norm: norm, Example: entry.Question}
			byNorm[norm] = r
		}
		r.Count++
		if entry.Question != "" {
			r.Example = entry.Question
		}
		r.LastSeen = entry.CreatedAt.UTC().Format("2006-01-02")
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "read: %v\n", err)
		os.Exit(1)
	}

	rows := make([]*row, 0, len(byNorm))
	for _, r := range byNorm {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Count != rows[j].Count {
			return rows[i].Count > rows[j].Count
		}
		return rows[i].Norm < rows[j].Norm
	})

	limit := *top
	if limit > len(rows) {
		limit = len(rows)
	}
	fmt.Printf("questions=%d unique=%d showing=%d from %s\n\n", total, len(rows), limit, *path)
	fmt.Printf("%-6s %-12s %s\n", "count", "last", "example")
	for i := 0; i < limit; i++ {
		r := rows[i]
		fmt.Printf("%-6d %-12s %s\n", r.Count, r.LastSeen, r.Example)
	}
}
