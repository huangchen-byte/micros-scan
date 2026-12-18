package service

import (
	"sync"
	"time"
)

// TaskStatus represents the processing outcome of a scanned file.
type TaskStatus string

const (
	StatusSuccess TaskStatus = "success"
	StatusFailed  TaskStatus = "failed"
	StatusError   TaskStatus = "error"
)

// TaskRecord captures a single scanned file's processing outcome and metadata.
type TaskRecord struct {
	ID             string
	TraceID        string
	FileName       string // Original file name without archive status prefix
	SourcePath     string
	ArchivePath    string
	RecognizedCode string
	Engine         string // "qrcode", "barcode", or ""
	Status         TaskStatus
	ErrorMsg       string
	DurationMS     int64
	Timestamp      time.Time
}

// Stats holds cumulative counters and active queue depth.
type Stats struct {
	Total   int64
	Success int64
	Failed  int64
	Error   int64
	InQueue int64
}

// RecordStore stores the latest task records (bounded) and cumulative statistics.
type RecordStore struct {
	mu       sync.RWMutex
	capacity int
	version  uint64
	records  []TaskRecord
	stats    Stats
}

// NewRecordStore creates a RecordStore keeping up to capacity latest records.
func NewRecordStore(capacity int) *RecordStore {
	if capacity <= 0 {
		capacity = 500
	}
	return &RecordStore{
		capacity: capacity,
		records:  make([]TaskRecord, 0, capacity),
	}
}

// Add inserts a new TaskRecord at the head (newest first) and increments stats.
func (s *RecordStore) Add(rec TaskRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stats.Total++
	s.incStatusLocked(rec.Status, 1)

	if len(s.records) >= s.capacity {
		s.records = append([]TaskRecord{rec}, s.records[:s.capacity-1]...)
	} else {
		s.records = append([]TaskRecord{rec}, s.records...)
	}
	s.version++
}

// Update replaces an existing record with the same ID and adjusts status counters.
func (s *RecordStore) Update(rec TaskRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.records {
		if s.records[i].ID == rec.ID {
			oldStatus := s.records[i].Status
			if oldStatus != rec.Status {
				s.incStatusLocked(oldStatus, -1)
				s.incStatusLocked(rec.Status, 1)
			}
			s.records[i] = rec
			s.version++
			return true
		}
	}
	return false
}

func (s *RecordStore) incStatusLocked(status TaskStatus, delta int64) {
	switch status {
	case StatusSuccess:
		s.stats.Success += delta
	case StatusFailed:
		s.stats.Failed += delta
	case StatusError:
		s.stats.Error += delta
	}
}

// Get returns a copy of the record matching id.
func (s *RecordStore) Get(id string) (TaskRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.records {
		if r.ID == id {
			return r, true
		}
	}
	return TaskRecord{}, false
}

// VersionAndStats returns the monotonic record mutation counter and current cumulative stats without copying records.
func (s *RecordStore) VersionAndStats(inQueue int64) (uint64, Stats) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st := s.stats
	st.InQueue = inQueue
	return s.version, st
}

// Snapshot returns a copy of all retained records and cumulative stats.
func (s *RecordStore) Snapshot(inQueue int64) ([]TaskRecord, Stats) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]TaskRecord, len(s.records))
	copy(out, s.records)
	st := s.stats
	st.InQueue = inQueue
	return out, st
}
