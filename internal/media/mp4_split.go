package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Windows restores the stream's own sound after this much silence (#259).
	splitMute     = 8 * time.Second
	mp4SplitVideo = "video-only.mp4"
	mp4SplitAudio = "audio-source.mp4"
	mp4SplitBlock = 2 << 20
	mp4SplitKeep  = 12 // blocks held, 24 MiB, so long 1080P lookahead stays shared (#78)
	// Long Douyin videos can exceed 2 MiB of moov data (about 48 KB per minute, #943).
	mp4SplitMaxHead       = 32 << 20
	mp4SplitFetchAttempts = 3
)

var (
	mp4SplitRetryBackoff = []time.Duration{
		200 * time.Millisecond,
		600 * time.Millisecond,
	}
	mp4SplitBlockTimeout = 25 * time.Second
	// mp4SplitRangeTimeout is the inactivity timeout while filling an MP4 split
	// block: reset on every chunk received so slow links (<140 KB/s) finish 2 MiB
	// blocks without aborting mid-download (#408).
	mp4SplitRangeTimeout = 15 * time.Second
)

// mp4Split holds one copy of the compressed bytes for both Media Foundation
// readers. Either reader can ask for the whole tail or seek to any block.
// Touched blocks are fetched, plus the one after a finished block a reader
// is in; the least recently read go past
// mp4SplitKeep, and a reader that comes back to one fetches it again.
type mp4Split struct {
	route *proxyRoute
	// head is the file's first bytes, through its moov, and total its
	// size; openRange reads the bytes after head. A CENC route gives
	// them decrypted, as its stream.mp4 does (#223).
	head            []byte
	total           int64
	openRange       func(ctx context.Context, from, end int64) (io.ReadCloser, error)
	videoHead       []byte
	playCtx         context.Context
	stopSplit       context.CancelFunc
	retryBackoff    []time.Duration
	blockTimeout    time.Duration
	active          atomic.Bool
	failed          atomic.Bool
	bypassHeadCache atomic.Bool
	mu              sync.Mutex
	blocks          map[int64]*mp4Block
	recent          []int64 // the indexes in blocks, least recently read first
	audioBlock      int64   // last block index requested by mp4SplitAudio, -1 if none
	videoBlock      int64   // last block index requested by mp4SplitVideo, -1 if none
}

type mp4Block struct {
	mu        sync.Mutex
	data      []byte
	available int           // published prefix, immutable once a reader can see it
	changed   chan struct{} // nil when the fetch has finished
}

func (b *mp4Block) bytesAt(ctx context.Context, offset int) []byte {
	for {
		b.mu.Lock()
		n, changed := b.available, b.changed
		b.mu.Unlock()
		if offset < n {
			return b.data[offset:n:n]
		}
		if changed == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}

// fill publishes samples to both native readers as soon as the CDN sends them.
// A short preflight response can be continued at exactly the last byte read.
func (b *mp4Block) fill(body io.Reader, offset int, onProgress func(int)) (int, error) {
	for offset < len(b.data) {
		n, err := body.Read(b.data[offset:min(offset+(32<<10), len(b.data))])
		if n > 0 {
			offset += n
			b.mu.Lock()
			b.available = offset
			close(b.changed)
			b.changed = make(chan struct{})
			b.mu.Unlock()
			if onProgress != nil {
				onProgress(n)
			}
		}
		if err != nil {
			return offset, err
		}
	}
	return offset, nil
}

func newMP4Split(r *proxyRoute, head []byte, total int64, openRange func(ctx context.Context, from, end int64) (io.ReadCloser, error)) *mp4Split {
	if total < int64(len(head)) {
		return nil
	}
	patch, ok := mp4AudioTrackPatch(head, uint64(total))
	if !ok {
		return nil
	}
	videoHead := bytes.Clone(head)
	copy(videoHead[patch.offset:], patch.data)
	ctx, cancel := context.WithCancel(r.ctx)
	return &mp4Split{
		route:        r,
		head:         head,
		total:        total,
		openRange:    openRange,
		videoHead:    videoHead,
		playCtx:      ctx,
		stopSplit:    cancel,
		retryBackoff: slices.Clone(mp4SplitRetryBackoff),
		blockTimeout: min(mp4SplitBlockTimeout, mp4SplitRangeTimeout),
		blocks:       map[int64]*mp4Block{},
		audioBlock:   -1,
		videoBlock:   -1,
	}
}

func (s *mp4Split) stop() {
	s.stopSplit()
	s.mu.Lock()
	clear(s.blocks)
	s.recent = nil
	s.mu.Unlock()
}

// Only fast-start, non-fragmented files with one video and one AAC track
// are split. The original head and the offsets of all MP4 samples stay valid.
func mp4AudioTrackPatch(head []byte, total uint64) (bytePatch, bool) {
	moov, _ := mp4ProgressiveMoov(head, total, nil, 0)
	children, err := parseBoxes(moov.payload(head, 0), moov.payloadOffset())
	if err != nil {
		return bytePatch{}, false
	}
	var sound mp4Box
	video := false
	for _, track := range children {
		if track.typ == fourCC("mvex") {
			return bytePatch{}, false
		}
		if track.typ != fourCC("trak") {
			continue
		}
		mdia := mp4Child(head, track, fourCC("mdia"))
		hdlr := mp4Child(head, mdia, fourCC("hdlr")).payload(head, 0)
		if len(hdlr) < 12 {
			return bytePatch{}, false
		}
		minf := mp4Child(head, mdia, fourCC("minf"))
		stbl := mp4Child(head, minf, fourCC("stbl"))
		stsd := mp4Child(head, stbl, fourCC("stsd")).payload(head, 0)
		if len(stsd) < 16 || binary.BigEndian.Uint32(stsd[4:8]) != 1 {
			return bytePatch{}, false
		}
		switch string(hdlr[8:12]) {
		case "vide":
			if video || !mp4ClearVideoEntry(string(stsd[12:16])) {
				return bytePatch{}, false
			}
			video = true
		case "soun":
			if sound.size != 0 || !mp4AACEntry(stsd) || !mp4SimpleAudioEdit(head, track) {
				return bytePatch{}, false
			}
			sound = track
		default:
			return bytePatch{}, false
		}
	}
	if !video || sound.size == 0 {
		return bytePatch{}, false
	}
	return bytePatch{offset: sound.offset + 4, data: []byte("free")}, true
}

// mp4ProgressiveMoov finds a moov before mdat. During preflight rest starts
// just after head, allowing a larger index to be read on the same response,
// up to reach bytes into the file: a moov past it is not read at all.
func mp4ProgressiveMoov(head []byte, total uint64, rest io.Reader, reach uint64) (mp4Box, []byte) {
	ensure := func(end uint64) bool {
		if end <= uint64(len(head)) {
			return true
		}
		if rest == nil || end > min(total, mp4SplitMaxHead, reach) {
			return false
		}
		start := len(head)
		head = append(head, make([]byte, int(end)-start)...)
		n, err := io.ReadFull(rest, head[start:])
		head = head[:start+n]
		return err == nil
	}
	var moov mp4Box
	for at := uint64(0); ensure(at + 8); {
		box, err := parseBoxHeader(head[at:], at, total)
		if err == io.ErrUnexpectedEOF && ensure(min(at+32, total)) {
			box, err = parseBoxHeader(head[at:], at, total)
		}
		if err != nil || at == 0 && box.typ != fourCC("ftyp") || box.typ == fourCC("moof") {
			break
		}
		switch box.typ {
		case fourCC("mdat"):
			return moov, head
		case fourCC("moov"):
			if moov.size != 0 {
				return mp4Box{}, head
			}
			moov = box
		}
		if moov.size == 0 && box.end() > uint64(len(head)) {
			break
		}
		at = box.end()
	}
	return mp4Box{}, head
}

func mp4Child(head []byte, parent mp4Box, typ [4]byte) mp4Box {
	children, err := parseBoxes(parent.payload(head, 0), parent.payloadOffset())
	if err == nil {
		for _, child := range children {
			if child.typ == typ {
				return child
			}
		}
	}
	return mp4Box{}
}

func mp4ClearVideoEntry(codec string) bool {
	switch codec {
	case "avc1", "avc3", "hvc1", "hev1", "av01":
		return true
	}
	return false
}

func mp4AACEntry(stsd []byte) bool {
	if string(stsd[12:16]) != "mp4a" {
		return false
	}
	var meta InitTrackMeta
	if parseInitStsd(stsd, &meta) != nil {
		return false
	}
	switch meta.AudioObjectType {
	case 2, 5, 29: // AAC-LC, HE-AAC and HE-AAC v2
		return true
	}
	return false
}

// A single media edit can trim AAC priming. Other edit lists need a
// decoder that follows timestamps across leading silence or timeline gaps.
func mp4SimpleAudioEdit(head []byte, track mp4Box) bool {
	edts := mp4Child(head, track, fourCC("edts"))
	if edts.size == 0 {
		return true
	}
	elst := mp4Child(head, edts, fourCC("elst")).payload(head, 0)
	if len(elst) < 8 || binary.BigEndian.Uint32(elst[4:8]) != 1 {
		return false
	}
	switch elst[0] {
	case 0:
		return len(elst) == 20 && int32(binary.BigEndian.Uint32(elst[12:16])) >= 0 && binary.BigEndian.Uint32(elst[16:]) == 1<<16
	case 1:
		return len(elst) == 28 && int64(binary.BigEndian.Uint64(elst[16:24])) >= 0 && binary.BigEndian.Uint32(elst[24:]) == 1<<16
	}
	return false
}

func (s *mp4Split) serve(w http.ResponseWriter, r *http.Request, leaf string) bool {
	if !s.active.Load() || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	head := s.head
	switch leaf {
	case mp4SplitVideo:
		head = s.videoHead
	case mp4SplitAudio:
	case "stream.mp4":
		if s.failed.Load() || s.playCtx.Err() != nil {
			return false // restore the unmodified proxy's recovery path
		}
	default:
		return false
	}
	ctx := r.Context()
	if leaf != "stream.mp4" {
		if s.failed.Load() || s.playCtx.Err() != nil {
			http.Error(w, "MP4 split unavailable", http.StatusBadGateway)
			return true
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(s.playCtx, cancel)
		defer stop()
	}
	total := s.total
	start, end, partial, ok := parseSingleByteRange(r.Header.Get("Range"), total)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return true
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	if partial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.WriteHeader(http.StatusPartialContent)
	}
	if r.Method == http.MethodHead {
		return true
	}
	headLen := int64(len(head))
	if start < headLen {
		to := min(end+1, headLen)
		if _, err := w.Write(head[start:to]); err != nil {
			return true
		}
		start = to
		if f, ok := w.(http.Flusher); ok && start <= end {
			f.Flush()
		}
	}
	fl, canFlush := w.(http.Flusher)
	for start <= end && ctx.Err() == nil {
		index := (start - headLen) / mp4SplitBlock
		from := headLen + index*mp4SplitBlock
		block := s.block(leaf, index, from, min(from+mp4SplitBlock, total)-1)
		if block == nil {
			break
		}
		data := block.bytesAt(ctx, int(start-from))
		if len(data) == 0 {
			break
		}
		to := min(end+1, start+int64(len(data)))
		if _, err := w.Write(data[:to-start]); err != nil {
			break
		}
		if canFlush {
			fl.Flush()
		}
		start = to
	}
	return true
}

func (s *mp4Split) block(leaf string, index, from, end int64) *mp4Block {
	s.mu.Lock()
	switch leaf {
	case mp4SplitAudio:
		s.audioBlock = index
	case mp4SplitVideo:
		s.videoBlock = index
	}
	block := s.blocks[index]
	if block == nil {
		block = s.startBlockLocked(index, from, end)
	}
	if block != nil {
		s.touchLocked(index)
		s.readAheadLocked(index, block)
	}
	s.mu.Unlock()
	return block
}

func (s *mp4Split) startBlockLocked(index, from, end int64) *mp4Block {
	if s.failed.Load() || s.playCtx.Err() != nil {
		return nil
	}
	block := &mp4Block{data: make([]byte, end-from+1), changed: make(chan struct{})}
	s.blocks[index] = block
	go s.fetchBlock(block, index, from, end)
	return block
}

func (s *mp4Split) touchLocked(index int64) {
	s.recent = append(slices.DeleteFunc(s.recent, func(i int64) bool { return i == index }), index)
	if len(s.recent) > mp4SplitKeep {
		evict := s.pickEvictLocked(index)
		delete(s.blocks, s.recent[evict])
		s.recent = append(s.recent[:evict], s.recent[evict+1:]...)
	}
}

// readAheadLocked starts the block after index once index has arrived, so a
// reader crossing into it does not wait a whole CDN round trip with Media
// Foundation's small buffer running dry: playback froze for seconds at
// block boundaries. Only one block ahead, and only after the current one,
// so a slow link never splits its bandwidth.
func (s *mp4Split) readAheadLocked(index int64, current *mp4Block) {
	current.mu.Lock()
	done := current.changed == nil && current.available == len(current.data)
	current.mu.Unlock()
	next := index + 1
	from := int64(len(s.head)) + next*mp4SplitBlock
	if !done || from >= s.total || s.blocks[next] != nil {
		return
	}
	if s.startBlockLocked(next, from, min(from+mp4SplitBlock, s.total)-1) != nil {
		s.touchLocked(next)
	}
}

// pickEvictLocked chooses which entry in s.recent to drop when over mp4SplitKeep.
// It prefers blocks already passed by both readers, and avoids evicting the
// slower audio reader's active window while video buffers ahead.
func (s *mp4Split) pickEvictLocked(current int64) int {
	if s.audioBlock >= 0 && s.videoBlock >= 0 {
		behind := min(s.audioBlock, s.videoBlock)
		for i, idx := range s.recent {
			if idx != current && idx < behind {
				return i
			}
		}
	}
	if s.audioBlock >= 0 {
		for i, idx := range s.recent {
			if idx != current && (idx < s.audioBlock || idx > s.audioBlock+2) {
				return i
			}
		}
	}
	for i, idx := range s.recent {
		if idx != current {
			return i
		}
	}
	return 0
}

type mp4RangeError struct {
	err             error
	retryable       bool
	bypassHeadCache bool
}

func (e *mp4RangeError) Error() string { return e.err.Error() }
func (e *mp4RangeError) Unwrap() error { return e.err }

func (s *mp4Split) fetchBlock(block *mp4Block, index, from, end int64) {
	defer func() {
		block.mu.Lock()
		close(block.changed)
		block.changed = nil
		block.mu.Unlock()
		// A reader still inside this block gets the next one started now.
		s.mu.Lock()
		if s.blocks[index] == block && (s.audioBlock == index || s.videoBlock == index) {
			s.readAheadLocked(index, block)
		}
		s.mu.Unlock()
	}()
	idleTimeout := s.blockTimeout
	if idleTimeout <= 0 {
		idleTimeout = mp4SplitRangeTimeout
	}
	offset := 0
	if from == int64(len(s.head)) {
		if rest := s.route.takeHeadRest(); rest != nil {
			restCtx, restDL, stopRest := withIdleDeadline(s.playCtx, idleTimeout, 0)
			stop := context.AfterFunc(restCtx, func() { rest.Close() })
			offset, _ = block.fill(rest, 0, func(n int) {
				restDL.bump()
				s.route.noteBytes(n)
			})
			stop()
			stopRest()
			rest.Close()
			if offset == len(block.data) {
				return
			}
		}
	}
	var lastErr error
	for attempt := 0; attempt < mp4SplitFetchAttempts; attempt++ {
		if s.playCtx.Err() != nil {
			lastErr = s.playCtx.Err()
			break
		}
		if attempt > 0 && len(s.retryBackoff) > 0 {
			backoff := s.retryBackoff[min(attempt-1, len(s.retryBackoff)-1)]
			if backoff > 0 {
				t := time.NewTimer(backoff)
				select {
				case <-t.C:
				case <-s.playCtx.Done():
					t.Stop()
					lastErr = s.playCtx.Err()
					goto done
				}
			}
		}
		attemptCtx, dl, stopAttempt := withIdleDeadline(s.playCtx, idleTimeout, 0)
		body, err := s.openRange(attemptCtx, from+int64(offset), end)
		if err != nil {
			err = dl.mapErr(err)
			stopAttempt()
			lastErr = err
			var re *mp4RangeError
			if errors.As(err, &re) {
				if re.bypassHeadCache {
					s.bypassHeadCache.Store(true)
				}
				if !re.retryable {
					break
				}
			}
			continue
		}
		dl.bump()
		offset, err = block.fill(body, offset, func(n int) {
			dl.bump()
			s.route.noteBytes(n)
		})
		body.Close()
		err = dl.mapErr(err)
		stopAttempt()
		if offset == len(block.data) {
			return
		}
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		lastErr = err
	}
done:
	if s.playCtx.Err() != nil {
		return
	}
	s.failed.Store(true)
	VideoDiagf("split MP4 range: %v", lastErr)
}

func (r *proxyRoute) openMP4Range(ctx context.Context, from, end int64) (io.ReadCloser, error) {
	extra := http.Header{
		"Accept-Encoding": {"identity"},
		"Range":           {fmt.Sprintf("bytes=%d-%d", from, end)},
	}
	if r.headETag != "" && !strings.HasPrefix(r.headETag, "W/") {
		extra.Set("If-Range", r.headETag)
	}
	resp, err := r.fetchRootOnce(ctx, http.MethodGet, extra)
	if err != nil {
		return nil, &mp4RangeError{err: err, retryable: ctx.Err() == nil}
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		resp.Body.Close()
		return nil, &mp4RangeError{
			err:       fmt.Errorf("media: transient HTTP %d for bytes %d-%d", resp.StatusCode, from, end),
			retryable: true,
		}
	}
	if resp.StatusCode == http.StatusOK {
		resp.Body.Close()
		return nil, &mp4RangeError{
			err:             fmt.Errorf("media: expected bytes %d-%d/%d, got HTTP 200", from, end, r.headTotal),
			bypassHeadCache: true,
		}
	}
	if respETag := resp.Header.Get("ETag"); r.headETag != "" && respETag != "" &&
		!strings.HasPrefix(r.headETag, "W/") && !strings.HasPrefix(respETag, "W/") &&
		respETag != r.headETag {
		resp.Body.Close()
		return nil, &mp4RangeError{
			err:             fmt.Errorf("media: source ETag changed from %q to %q", r.headETag, respETag),
			bypassHeadCache: true,
		}
	}
	cr := resp.Header.Get("Content-Range")
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Encoding") != "" || !validMP4BlockRange(cr, from, end, r.headTotal) {
		resp.Body.Close()
		return nil, &mp4RangeError{
			err:             fmt.Errorf("media: expected bytes %d-%d/%d, got HTTP %d %q", from, end, r.headTotal, resp.StatusCode, cr),
			bypassHeadCache: true,
		}
	}
	return resp.Body, nil
}

// validMP4BlockRange checks that a 206 Content-Range starts at wantStart, covers
// at least through wantEnd, and matches wantTotal when the total is present.
func validMP4BlockRange(cr string, wantStart, wantEnd, wantTotal int64) bool {
	if !validTailContentRange(cr, wantStart, wantTotal) {
		return false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cr), "bytes "))
	rangePart, _, _ := strings.Cut(spec, "/")
	_, endStr, _ := strings.Cut(rangePart, "-")
	last, err := strconv.ParseInt(strings.TrimSpace(endStr), 10, 64)
	return err == nil && last >= wantEnd
}

// mp4IndexTail reads a file on from byte from, for the rest of a moov its
// head stopped in. It opens its range only once read: a complete index or a
// trailing moov needs no request.
type mp4IndexTail struct {
	ctx   context.Context
	route *proxyRoute
	from  int64
	body  io.ReadCloser
}

func (t *mp4IndexTail) Read(p []byte) (int, error) {
	if t.body == nil {
		r := t.route
		body, err := r.openMP4Range(t.ctx, t.from, min(r.headTotal, mp4SplitMaxHead)-1)
		if err != nil {
			return 0, err
		}
		t.body = body
	}
	n, err := t.body.Read(p)
	t.route.noteBytes(n)
	return n, err
}

// close closes the range if it was opened, reporting whether it was.
func (t *mp4IndexTail) close() bool {
	if t.body == nil {
		return false
	}
	t.body.Close()
	return true
}
