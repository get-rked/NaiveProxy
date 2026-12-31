package forwardproxy

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"golang.org/x/sys/unix"
)

// Reuse immutable rows, never pointers into live device history. Changes to
// metadata invalidate the row under store.mu. Traffic updates only touch the
// account's counter lock. The cached snapshot belongs to the single writer.
type usageRow struct {
	last            time.Time
	total, up, down int64
	data            []byte
}

func (s *accountingStore) invalidateUsageLocked(name string) {
	s.changed = true
	if s.metadataDirty == nil {
		s.metadataDirty = make(map[string]bool)
	}
	s.metadataDirty[name] = true
}

func (s *accountingStore) flush() error {
	s.writer.Lock()
	defer s.writer.Unlock()
	s.mu.Lock()
	if !s.trafficDirty.Swap(false) && !s.changed {
		s.mu.Unlock()
		return nil
	}
	updates := make(map[string]accountUsage)
	for name, u := range s.users {
		u = s.mergeTrafficLocked(name, u)
		row, ok := s.rows[name]
		if !ok || s.metadataDirty[name] || row.last != u.LastActivity ||
			row.total != u.UsedBytes || row.up != u.UploadedBytes || row.down != u.DownloadedBytes {
			updates[name] = cloneUsage(u)
		}
	}
	for name := range s.rows {
		if _, ok := s.users[name]; !ok {
			delete(s.rows, name)
		}
	}
	s.metadataDirty = nil
	s.changed = false
	s.mu.Unlock()

	if s.path == "" {
		return nil
	}
	if err := s.writeUsageRows(updates); err != nil {
		s.mu.Lock()
		s.changed = true
		s.rows = nil
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *accountingStore) writeUsageRows(updates map[string]accountUsage) error {
	if s.rows == nil {
		s.rows = make(map[string]usageRow)
	}
	for name, u := range updates {
		data, err := json.Marshal(u)
		if err != nil {
			return err
		}
		s.rows[name] = usageRow{u.LastActivity, u.UsedBytes, u.UploadedBytes, u.DownloadedBytes, data}
	}
	names := make([]string, 0, len(s.rows))
	for name := range s.rows {
		names = append(names, name)
	}
	sort.Strings(names)
	var out bytes.Buffer
	out.WriteString(`{"users":{`)
	for i, name := range names {
		if i > 0 {
			out.WriteByte(',')
		}
		key, err := json.Marshal(name)
		if err != nil {
			return err
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(s.rows[name].data)
		// JSON whitespace keeps later rows in place when counters gain digits.
		// Bound padding to 63 bytes per user.
		for len(names) >= 64 && out.Len()%64 != 0 {
			out.WriteByte(' ')
		}
	}
	out.WriteString("}}\n")
	return publishUsage(s.path, out.Bytes())
}

func publishUsage(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".traffic-usage-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tmp.Chmod(0600); err != nil {
		return err
	}
	if err := writeUsageBlocks(tmp, path, data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// A reflink is private to the temporary file. On filesystems without
// copy-on-write, the ordinary atomic full write remains the fallback.
func writeUsageBlocks(tmp *os.File, path string, data []byte) error {
	const page = 4096
	cloned := false
	if len(data) >= 16*page {
		prev, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err == nil {
			if st, err := prev.Stat(); err == nil && st.Mode().IsRegular() && st.Size() == int64(len(data)) {
				cloned = unix.IoctlFileClone(int(tmp.Fd()), int(prev.Fd())) == nil
			}
			prev.Close()
		}
	}
	if !cloned {
		if err := tmp.Truncate(0); err != nil {
			return err
		}
		_, err := tmp.WriteAt(data, 0)
		return err
	}
	var buf [page]byte
	for start := 0; start < len(data); start += page {
		part := data[start:min(start+page, len(data))]
		old := buf[:len(part)]
		if _, err := tmp.ReadAt(old, int64(start)); err != nil {
			return err
		}
		if !bytes.Equal(old, part) {
			if _, err := tmp.WriteAt(part, int64(start)); err != nil {
				return err
			}
		}
	}
	return tmp.Truncate(int64(len(data)))
}
