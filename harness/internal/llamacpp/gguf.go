package llamacpp

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// ggufMagic is how every model file of llama.cpp starts.
const ggufMagic = "GGUF"

var errNotGGUF = errors.New("it is not a GGUF model file")

// metadata is what a model file says about itself. A field is empty when it says nothing.
type metadata struct {
	architecture string
	// kind is "model", or for example "adapter" or "mmproj".
	kind string
	// context is the longest text that the model was trained on, in tokens.
	context int
	// tools is set when the chat template of the model knows tools.
	tools bool
}

// projector reports whether the file only holds what another model needs to see pictures.
func (m metadata) projector() bool { return m.architecture == "clip" || m.kind == "mmproj" }

// The types of values in a GGUF file, as its specification numbers them.
const (
	ggufUint32 = 4
	ggufString = 8
	ggufArray  = 9
	ggufUint64 = 10
)

var ggufSizes = map[uint32]int64{0: 1, 1: 1, 2: 2, 3: 2, ggufUint32: 4, 5: 4, 6: 4, 7: 1, ggufUint64: 8, 11: 8, 12: 8}

// maxTemplate is the longest text that muxon reads from a model file.
const maxTemplate = 4 << 20

type readFile struct {
	size     int64
	modified time.Time
	metadata metadata
}

// readFiles keeps what was read, because the metadata of a model has several megabytes.
var readFiles sync.Map

func readMetadata(path string) (metadata, error) {
	info, err := os.Stat(path)
	if err != nil {
		return metadata{}, err
	}
	if known, ok := readFiles.Load(path); ok {
		if known := known.(readFile); known.size == info.Size() && known.modified.Equal(info.ModTime()) {
			return known.metadata, nil
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return metadata{}, err
	}
	defer file.Close()
	data, err := parseMetadata(file)
	if err != nil {
		return metadata{}, err
	}
	readFiles.Store(path, readFile{size: info.Size(), modified: info.ModTime(), metadata: data})
	return data, nil
}

// parseMetadata reads the start of a model file. It returns what it understood of a file
// that is damaged or of a newer version, because llama.cpp can say best what is wrong.
func parseMetadata(file io.Reader) (metadata, error) {
	r := &ggufReader{r: bufio.NewReaderSize(file, 1<<20)}
	if string(r.bytes(4)) != ggufMagic {
		return metadata{}, errNotGGUF
	}
	r.short = r.uint32() == 1
	r.count()
	pairs := r.count()
	var out metadata
	lengths := map[string]int{}
	for i := uint64(0); i < pairs && r.err == nil; i++ {
		key := r.text()
		kind := r.uint32()
		switch {
		case kind == ggufString && key == "general.architecture":
			out.architecture = r.text()
		case kind == ggufString && key == "general.type":
			out.kind = r.text()
		case kind == ggufString && strings.HasPrefix(key, "tokenizer.chat_template"):
			out.tools = strings.Contains(r.text(), "tools") || out.tools
		case kind == ggufUint32 && strings.HasSuffix(key, ".context_length"):
			lengths[key] = int(r.uint32())
		case kind == ggufUint64 && strings.HasSuffix(key, ".context_length"):
			lengths[key] = int(min(r.uint64(), 1<<31-1))
		default:
			r.skip(kind)
		}
	}
	out.context = lengths[out.architecture+".context_length"]
	return out, nil
}

// ggufReader reads the values of a model file until the first error.
type ggufReader struct {
	r   *bufio.Reader
	err error
	// short is set for the first version of the format, with 32 bits for each length.
	short bool
}

func (r *ggufReader) bytes(n int) []byte {
	if r.err != nil {
		return nil
	}
	out := make([]byte, n)
	if _, r.err = io.ReadFull(r.r, out); r.err != nil {
		return nil
	}
	return out
}

func (r *ggufReader) uint32() uint32 {
	if b := r.bytes(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *ggufReader) uint64() uint64 {
	if b := r.bytes(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (r *ggufReader) count() uint64 {
	if r.short {
		return uint64(r.uint32())
	}
	return r.uint64()
}

func (r *ggufReader) text() string {
	n := r.count()
	if n > maxTemplate {
		r.fail()
		return ""
	}
	return string(r.bytes(int(n)))
}

func (r *ggufReader) fail() {
	if r.err == nil {
		r.err = errors.New("unexpected value")
	}
}

func (r *ggufReader) discard(n uint64) {
	const step = 1 << 30
	for ; n > 0 && r.err == nil; n -= min(n, step) {
		_, r.err = r.r.Discard(int(min(n, step)))
	}
}

func (r *ggufReader) skip(kind uint32) {
	switch kind {
	case ggufString:
		r.discard(r.count())
	case ggufArray:
		of, n := r.uint32(), r.count()
		if size, ok := ggufSizes[of]; ok && n < 1<<40 {
			r.discard(n * uint64(size))
			return
		}
		for ; n > 0 && r.err == nil; n-- {
			r.skip(of)
		}
	default:
		size, ok := ggufSizes[kind]
		if !ok {
			r.fail()
			return
		}
		r.discard(uint64(size))
	}
}
