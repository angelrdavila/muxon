// Package microphone records speech from the microphone of the user. A recording stays in
// memory and is never written to a file.
package microphone

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

const (
	// Rate is the number of samples in a second. Models for speech take 16 kHz.
	Rate = 16000
	// MaxLength is how long a recording may be. It then ends on its own.
	MaxLength = 10 * time.Minute

	sampleBytes = 2
	maxBytes    = int(MaxLength/time.Second) * Rate * sampleBytes
	// minBytes is less than any word takes.
	minBytes = Rate * sampleBytes / 5
	// silence is the loudest sample that a microphone without sound gives, of 32767.
	silence = 32
)

var (
	// ErrShort means that the recording ended before the user could say something.
	ErrShort = errors.New("the recording is too short")
	// ErrSilent means that the microphone gave no sound at all.
	ErrSilent = errors.New("the microphone gave no sound. Check that it is not muted, that the right one is the default of your system, and that programs may use it")
)

// source records until ctx ends, and passes on everything up to then. The samples are
// mono, signed 16-bit and little-endian, at [Rate].
type source func(ctx context.Context, add func([]byte)) error

// Recording is sound that is being recorded. It is safe for concurrent use.
type Recording struct {
	cancel context.CancelFunc
	done   chan struct{}

	mu  sync.Mutex
	pcm []byte
	err error
}

// Start begins to record. Command replaces the way that muxon records on this system: a
// program with its arguments that writes raw samples to its output, as 16-bit signed
// little-endian numbers, mono, at [Rate]. Call [Recording.Stop] in every case.
func Start(command []string) (*Recording, error) {
	from, err := open(command)
	if err != nil {
		return nil, err
	}
	return record(from), nil
}

func open(command []string) (source, error) {
	if len(command) > 0 {
		return openProgram(command)
	}
	return openDefault()
}

func record(from source) *Recording {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Recording{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		defer cancel()
		err := from(ctx, r.add)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.err = err
	}()
	return r
}

func (r *Recording) add(samples []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pcm = append(r.pcm, samples[:min(len(samples), maxBytes-len(r.pcm))]...)
	if len(r.pcm) == maxBytes {
		r.cancel()
	}
}

// Done is closed when the recording has ended, also when that was not asked for.
func (r *Recording) Done() <-chan struct{} { return r.done }

// Stop ends the recording and returns it as a WAV file. What was recorded before a failure
// counts.
func (r *Recording) Stop() ([]byte, error) {
	r.cancel()
	<-r.done
	r.mu.Lock()
	defer r.mu.Unlock()
	pcm := r.pcm[:len(r.pcm)/sampleBytes*sampleBytes]
	switch {
	case len(pcm) < minBytes && r.err != nil:
		return nil, r.err
	case len(pcm) < minBytes:
		return nil, ErrShort
	case isSilent(pcm):
		return nil, ErrSilent
	}
	return wav(pcm), nil
}

func isSilent(pcm []byte) bool {
	for i := 0; i < len(pcm); i += sampleBytes {
		sample := int16(binary.LittleEndian.Uint16(pcm[i:])) //nolint:gosec // G115: the bits are a signed number
		if sample > silence || sample < -silence {
			return false
		}
	}
	return true
}

// wav returns the samples with the header of a WAV file.
func wav(pcm []byte) []byte {
	const headerBytes = 44
	number := binary.LittleEndian
	size := uint32(len(pcm)) //nolint:gosec // G115: a recording has at most maxBytes
	out := make([]byte, 0, headerBytes+len(pcm))
	out = append(out, "RIFF"...)
	out = number.AppendUint32(out, headerBytes-8+size)
	out = append(out, "WAVEfmt "...)
	out = number.AppendUint32(out, 16)
	out = number.AppendUint16(out, 1)
	out = number.AppendUint16(out, 1)
	out = number.AppendUint32(out, Rate)
	out = number.AppendUint32(out, Rate*sampleBytes)
	out = number.AppendUint16(out, sampleBytes)
	out = number.AppendUint16(out, 8*sampleBytes)
	out = append(out, "data"...)
	out = number.AppendUint32(out, size)
	return append(out, pcm...)
}
