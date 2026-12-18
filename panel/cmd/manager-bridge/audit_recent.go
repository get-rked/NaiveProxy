package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"naiveproxy-panel/internal/auditpolicy"
)

// Read newest segments first and stop as soon as the list is full. A periodic
// panel refresh should only parse the records it needs, even on a busy server.
// The caller holds the root audit lock throughout, including across rotations.
func (b bridge) recentAuditLocked(limit int) ([]auditEvent, error) {
	events := make([]auditEvent, 0, limit)
	for i := 0; i <= auditpolicy.MaxSegments && len(events) < limit; i++ {
		f, err := auditOpen(b.auditPath(i))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		events, err = readRecentAudit(f, events, limit)
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	slices.Reverse(events)
	return events, nil
}

func readRecentAudit(f *os.File, events []auditEvent, limit int) ([]auditEvent, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Leave room for a partial record at the start of each block.
	block := make([]byte, 64<<10)
	var partial []byte
	for end := info.Size(); end > 0 && len(events) < limit; {
		n := min(end, int64(len(block)))
		end -= n
		if _, err = f.ReadAt(block[:n], end); err != nil {
			return nil, err
		}
		data := append(block[:n:n], partial...)
		start := 0
		if end > 0 {
			start = bytes.IndexByte(data, '\n') + 1
			if start == 0 || start > bufio.MaxScanTokenSize {
				return nil, bufio.ErrTooLong
			}
			partial = bytes.Clone(data[:start])
		}
		for len(data) > start && len(events) < limit {
			data = bytes.TrimSuffix(data, []byte{'\n'})
			prev := bytes.LastIndexByte(data, '\n') + 1
			line := data[prev:]
			if len(line) >= bufio.MaxScanTokenSize {
				return nil, bufio.ErrTooLong
			}
			var event auditEvent
			if json.Unmarshal(line, &event) == nil && event.At > 0 && !strings.ContainsAny(event.Action, "\n\r") {
				events = append(events, event)
			}
			data = data[:prev]
		}
	}
	return events, nil
}
