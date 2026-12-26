// Package publisherbytes owns only temporary byte capture and replay. It owns
// no artifact format, producer check, publication decision or transport.
package publisherbytes

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// Snapshot retains the captured bytes in a private, temporary file. The file
// handle and path are not exposed to platform callbacks. Readers must not
// outlive Close; this is not an authentication or hostile-host boundary.
type Snapshot struct {
	file *os.File
	size int64
}

// ErrMeasurement identifies a missing, invalid or mismatching expected size.
var ErrMeasurement = errors.New("independent byte count mismatch")

// Capture consumes a single source stream, bounded by the independently
// reported size plus one byte. The owner must still verify digest, coordinates
// and evidence using Reader before any callback receives bytes.
func Capture(source io.Reader, expected int64) (*Snapshot, error) {
	if source == nil {
		return nil, fmt.Errorf("missing source stream")
	}
	if expected <= 0 || expected == math.MaxInt64 {
		return nil, ErrMeasurement
	}
	file, err := os.CreateTemp("", "ptsip-publisher-*")
	if err != nil {
		return nil, err
	}
	snapshot := &Snapshot{file: file, size: expected}
	count, err := io.Copy(file, io.LimitReader(source, expected+1))
	if err == nil && count != expected {
		err = fmt.Errorf("%w: captured %d, expected %d", ErrMeasurement, count, expected)
	}
	if err != nil {
		return nil, errors.Join(err, snapshot.Close())
	}
	return snapshot, nil
}

// readView deliberately exposes only Read, not the underlying file, path,
// writer, or SectionReader. Each view starts at byte zero independently.
type readView struct {
	read func([]byte) (int, error)
}

func (view readView) Read(p []byte) (int, error) { return view.read(p) }

func (snapshot *Snapshot) Reader() io.Reader {
	return readView{read: io.NewSectionReader(snapshot.file, 0, snapshot.size).Read}
}

func (snapshot *Snapshot) Close() error {
	return errors.Join(snapshot.file.Close(), os.Remove(snapshot.file.Name()))
}
