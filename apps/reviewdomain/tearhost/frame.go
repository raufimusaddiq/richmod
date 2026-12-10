package tearhost

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const maxFrameBytes = 1 << 20
const maxDepth = 64
const maxReassembled = 64 << 20
const maxChunks = 4096
const maxInFlight = 16

type reassembler struct {
	streams    map[string]*partialFrame
	totalBytes int
}

type partialFrame struct {
	total    uint32
	received uint32
	bytes    int
	parts    [][]byte
}

func newReassembler() *reassembler {
	return &reassembler{streams: map[string]*partialFrame{}}
}

func trimLine(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func (r *reassembler) pushLine(line []byte) ([]byte, bool, error) {
	if len(line) > maxFrameBytes {
		return nil, false, fmt.Errorf("frame too large: %d bytes exceeds %d", len(line), maxFrameBytes)
	}
	if jsonDepth(line) > maxDepth {
		return nil, false, fmt.Errorf("frame too deep: exceeds %d", maxDepth)
	}
	trimmed := trimLine(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, &strayError{text: string(trimmed)}
	}
	var probe map[string]json.RawMessage
	if json.Unmarshal(trimmed, &probe) != nil {
		return trimmed, true, nil
	}
	rawChunk, hasChunk := probe["chunk"]
	if !hasChunk {
		return trimmed, true, nil
	}
	if len(probe) != 2 {
		return nil, false, fmt.Errorf("chunk envelope must have exactly 'v' and 'chunk'")
	}
	var env struct {
		V     int             `json:"v"`
		Chunk json.RawMessage `json:"chunk"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, false, fmt.Errorf("invalid chunk envelope: %v", err)
	}
	_ = rawChunk
	if env.V != 4 {
		return nil, false, fmt.Errorf("unsupported protocol version: %d (expected 4)", env.V)
	}
	var body struct {
		ID    string `json:"id"`
		Seq   uint32 `json:"seq"`
		Total uint32 `json:"total"`
		Data  string `json:"data"`
	}
	if err := checkDupKeys(string(trimmed)); err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(env.Chunk, &body); err != nil {
		return nil, false, fmt.Errorf("invalid chunk: %v", err)
	}
	idNum, err := parseDec(body.ID)
	if err != nil {
		return nil, false, err
	}
	_ = idNum
	if body.Total == 0 {
		return nil, false, fmt.Errorf("chunk: 'total' must be at least 1")
	}
	maxC := uint32(maxChunks)
	if uint32(maxReassembled) < maxC {
		maxC = uint32(maxReassembled)
	}
	if body.Total > maxC {
		return nil, false, fmt.Errorf("chunk: 'total' %d exceeds limit %d", body.Total, maxC)
	}
	if body.Seq >= body.Total {
		return nil, false, fmt.Errorf("chunk: seq %d is out of range for total %d", body.Seq, body.Total)
	}
	decoded, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil {
		return nil, false, fmt.Errorf("chunk: invalid base64 payload")
	}
	if body.Total > 1 && len(decoded) == 0 {
		return nil, false, fmt.Errorf("chunk: empty payload in multi-chunk frame")
	}
	id := body.ID
	existing, ok := r.streams[id]
	if !ok && len(r.streams) >= maxInFlight {
		return nil, false, fmt.Errorf("chunk: too many concurrent in-flight streams (limit %d)", maxInFlight)
	}
	if ok {
		if existing.total != body.Total {
			r.remove(id)
			return nil, false, fmt.Errorf("chunk: stream %s changed total from %d to %d", id, existing.total, body.Total)
		}
		if existing.parts[body.Seq] != nil {
			r.remove(id)
			return nil, false, fmt.Errorf("chunk: duplicate seq %d for stream %s", body.Seq, id)
		}
	}
	if r.totalBytes+len(decoded) > maxReassembled {
		r.remove(id)
		return nil, false, fmt.Errorf("frame too large: %d bytes exceeds %d", r.totalBytes+len(decoded), maxReassembled)
	}
	if !ok {
		existing = &partialFrame{total: body.Total, parts: make([][]byte, body.Total)}
		r.streams[id] = existing
	}
	existing.parts[body.Seq] = decoded
	existing.bytes += len(decoded)
	existing.received++
	r.totalBytes += len(decoded)
	if existing.received < existing.total {
		return nil, false, nil
	}
	fin := r.removeFull(id)
	var out []byte
	for _, p := range fin.parts {
		out = append(out, p...)
	}
	return out, true, nil
}

func (r *reassembler) remove(id string) {
	if p, ok := r.streams[id]; ok {
		r.totalBytes -= p.bytes
		if r.totalBytes < 0 {
			r.totalBytes = 0
		}
		delete(r.streams, id)
	}
}

func (r *reassembler) removeFull(id string) *partialFrame {
	p := r.streams[id]
	r.totalBytes -= p.bytes
	if r.totalBytes < 0 {
		r.totalBytes = 0
	}
	delete(r.streams, id)
	return p
}

func (r *reassembler) inFlight() int { return len(r.streams) }

type strayError struct{ text string }

func (e *strayError) Error() string { return "stray output: " + e.text }

func readFrame(br *bufio.Reader, re *reassembler) ([]byte, error) {
	for {
		line, err := readLineCapped(br)
		if err == io.EOF {
			if re.inFlight() > 0 {
				return nil, fmt.Errorf("truncated chunked frame at EOF")
			}
			return nil, io.EOF
		}
		if err != nil {
			return nil, err
		}
		frame, done, perr := re.pushLine(line)
		if perr != nil {
			return nil, perr
		}
		if done {
			return frame, nil
		}
	}
}

func readLineCapped(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	capLimit := maxFrameBytes + 2
	for {
		b, err := br.ReadByte()
		if err != nil {
			if len(buf) > 0 {
				return buf, nil
			}
			return nil, err
		}
		if len(buf) <= capLimit {
			buf = append(buf, b)
		}
		if b == '\n' {
			return buf, nil
		}
	}
}

var chunkSeqCounter uint64

func encodeChunked(frame []byte, streamID uint64) [][]byte {
	if len(frame) <= maxFrameBytes {
		return [][]byte{frame}
	}
	overhead := 128
	maxB64 := maxFrameBytes - overhead
	rawPerChunk := (maxB64 / 4) * 3
	total := (len(frame) + rawPerChunk - 1) / rawPerChunk
	var lines [][]byte
	for idx := 0; idx < total; idx++ {
		start := idx * rawPerChunk
		end := start + rawPerChunk
		if end > len(frame) {
			end = len(frame)
		}
		data := base64.StdEncoding.EncodeToString(frame[start:end])
		env := fmt.Sprintf(`{"v":4,"chunk":{"id":"%d","seq":%d,"total":%d,"data":"%s"}}`+"\n", streamID, idx, total, data)
		lines = append(lines, []byte(env))
	}
	return lines
}

func writeFrame(w io.Writer, frame []byte) error {
	chunkSeqCounter++
	lines := encodeChunked(frame, chunkSeqCounter)
	for _, l := range lines {
		if _, err := w.Write(l); err != nil {
			return err
		}
	}
	return nil
}
