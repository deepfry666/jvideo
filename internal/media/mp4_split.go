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
	splitMute         = 8 * time.Second
	mp4SplitVideo     = "video-only.mp4"
	mp4SplitAudio     = "audio-source.mp4"
	mp4SplitBlock     = 2 << 20
	mp4SplitKeep      = 12 // blocks held, 24 MiB, so long 1080P lookahead stays shared (#78)
	mp4SplitKeepApart = 24 // the same while the two readers are further apart, 48 MiB
	// mp4SplitLead is how long before a block is in the next one is asked
	// for: more than a round trip to the CDN, and short enough that the two
	// share a slow line only at the end of the first.
	mp4SplitLead = 500 * time.Millisecond
	// mp4SplitSeekBlocks is the most blocks a seek asks for at once.
	mp4SplitSeekBlocks = 4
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
	// mp4SplitRestTimeout is the same for the rest of a response kept from
	// before the player opened. One the CDN let go of meanwhile stays silent,
	// and a new range takes a round trip, not 15 s (#294).
	mp4SplitRestTimeout = 3 * time.Second
)

// mp4Split holds one copy of the compressed bytes for both Media Foundation
// readers. Either reader can ask for the whole tail or seek to any block.
// Only the blocks read and the one after are fetched; the least recently read
// go past mp4SplitKeep, and a reader that comes back to one fetches it again.
// One that only the picture's reader is done with stays for the sound's, up
// to mp4SplitKeepApart: Media Foundation reads the picture some 8 s ahead,
// which at 30 Mbps is past mp4SplitKeep, and every block came twice.
//
// The one after is there before a reader is: while a read of Media
// Foundation's waits, it hands the decoder none of the seconds it holds
// already, and the picture stands for each round trip to the CDN, every half
// a second at 30 Mbps (#1059).
type mp4Split struct {
	route *proxyRoute
	// head is the file's first bytes, through its moov, and total its
	// size; openRange reads the bytes after head. A CENC route gives
	// them decrypted, as its stream.mp4 does (#223).
	head            []byte
	total           int64
	openRange       func(ctx context.Context, from, end int64) (io.ReadCloser, error)
	videoHead       []byte // head without the sound's track
	audioHead       []byte // head without the picture's, for mp4SplitReader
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
	whole           bool    // fetch every block, read or not (fetchWhole)
}

type mp4Block struct {
	mu        sync.Mutex
	data      []byte
	available int           // published prefix, immutable once a reader can see it
	changed   chan struct{} // nil when the fetch has finished

	// Guarded by mp4Split.mu: a reader reached the block, and the rest of it
	// comes within mp4SplitLead. Both start the next one.
	read, soon bool
	// The readers done with the block (mp4SplitVideo, mp4SplitAudio).
	videoDone, audioDone bool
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
	video, sound, ok := mp4SplitTracks(head, uint64(total))
	if !ok {
		return nil
	}
	without := func(track mp4Box) []byte {
		b := bytes.Clone(head)
		copy(b[track.offset+4:], "free")
		return b
	}
	ctx, cancel := context.WithCancel(r.ctx)
	return &mp4Split{
		route:        r,
		head:         head,
		total:        total,
		openRange:    openRange,
		videoHead:    without(sound),
		audioHead:    without(video),
		playCtx:      ctx,
		stopSplit:    cancel,
		retryBackoff: slices.Clone(mp4SplitRetryBackoff),
		blockTimeout: min(mp4SplitBlockTimeout, mp4SplitRangeTimeout),
		blocks:       map[int64]*mp4Block{},
	}
}

func (s *mp4Split) stop() {
	s.stopSplit()
	s.mu.Lock()
	clear(s.blocks)
	s.recent = nil
	s.mu.Unlock()
}

// mp4SplitTracks finds the two tracks of a file that can be split: only
// fast-start, non-fragmented ones with one video and one AAC track are. With
// either renamed in place, the offsets of all MP4 samples stay valid.
func mp4SplitTracks(head []byte, total uint64) (video, sound mp4Box, ok bool) {
	moov, _ := mp4ProgressiveMoov(head, total, nil, 0)
	children, err := parseBoxes(moov.payload(head, 0), moov.payloadOffset())
	if err != nil {
		return mp4Box{}, mp4Box{}, false
	}
	for _, track := range children {
		if track.typ == fourCC("mvex") {
			return mp4Box{}, mp4Box{}, false
		}
		if track.typ != fourCC("trak") {
			continue
		}
		mdia := mp4Child(head, track, fourCC("mdia"))
		hdlr := mp4Child(head, mdia, fourCC("hdlr")).payload(head, 0)
		if len(hdlr) < 12 {
			return mp4Box{}, mp4Box{}, false
		}
		minf := mp4Child(head, mdia, fourCC("minf"))
		stbl := mp4Child(head, minf, fourCC("stbl"))
		stsd := mp4Child(head, stbl, fourCC("stsd")).payload(head, 0)
		if len(stsd) < 16 || binary.BigEndian.Uint32(stsd[4:8]) != 1 {
			return mp4Box{}, mp4Box{}, false
		}
		switch string(hdlr[8:12]) {
		case "vide":
			if video.size != 0 || !mp4ClearVideoEntry(string(stsd[12:16])) {
				return mp4Box{}, mp4Box{}, false
			}
			video = track
		case "soun":
			if sound.size != 0 || !mp4AACEntry(stsd) || !mp4SimpleAudioEdit(head, track) {
				return mp4Box{}, mp4Box{}, false
			}
			sound = track
		default:
			return mp4Box{}, mp4Box{}, false
		}
	}
	return video, sound, video.size != 0 && sound.size != 0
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
		block := s.block(index)
		if block == nil {
			break
		}
		data := block.bytesAt(ctx, int(start-headLen-index*mp4SplitBlock))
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
		if start == min(headLen+(index+1)*mp4SplitBlock, total) {
			s.done(block, leaf)
		}
	}
	return true
}

// mp4SplitReader reads the file without its picture's track, for the sound's
// reader in this process (createMP4SplitReader). Media Foundation reads a URL a
// megabyte and more ahead before it hands over the first of the sound: 1.5 s
// on a CDN of 1.2 MB/s (#1501).
type mp4SplitReader struct {
	split *mp4Split
	ctx   context.Context

	mu    sync.Mutex
	pos   int64
	block int64 // the index of the block read last
}

// Read fills p but at the end of the file, waiting for the blocks in it.
func (r *mp4SplitReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.split
	if r.pos >= s.total {
		return 0, io.EOF
	}
	p = p[:min(int64(len(p)), s.total-r.pos)]
	headLen := int64(len(s.audioHead))
	n := 0
	for n < len(p) {
		var data []byte
		if r.pos < headLen {
			data = s.audioHead[r.pos:]
		} else {
			index := (r.pos - headLen) / mp4SplitBlock
			if index > r.block {
				s.soundPast(index)
			}
			r.block = index
			if block := s.block(index); block != nil {
				data = block.bytesAt(r.ctx, int(r.pos-headLen-index*mp4SplitBlock))
			}
		}
		if len(data) == 0 {
			if err := r.ctx.Err(); err != nil {
				return n, err
			}
			return n, io.ErrUnexpectedEOF
		}
		c := copy(p[n:], data)
		n += c
		r.pos += int64(c)
	}
	return n, nil
}

func (r *mp4SplitReader) Seek(offset int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += r.pos
	case io.SeekEnd:
		offset += r.split.total
	default:
		return 0, fmt.Errorf("media: seek from %d", whence)
	}
	if offset < 0 {
		return 0, fmt.Errorf("media: seek to %d", offset)
	}
	r.pos = offset
	return offset, nil
}

// block is block index, which a reader reached: nil once the split failed.
func (s *mp4Split) block(index int64) *mp4Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	block := s.startLocked(index)
	if block != nil {
		block.read = true
		if block.soon {
			s.startLocked(index + 1)
		}
	}
	return block
}

// seekTo asks at once for the blocks a seek to at takes. The decoder starts on
// the keyframe before it, 7 s back in some Douyin videos, and the picture
// stands until all of them are in: one after the other, that was a round trip
// to the CDN for each (#1059).
func (s *mp4Split) seekTo(at time.Duration) {
	from, to, ok := mp4SeekSpan(s.head, uint64(s.total), at)
	headLen := uint64(len(s.head))
	if !ok || to < headLen || to >= uint64(s.total) {
		return
	}
	first, last := int64(max(from, headLen)-headLen)/mp4SplitBlock, int64(to-headLen)/mp4SplitBlock
	for i := first; i <= min(last, first+mp4SplitSeekBlocks-1); i++ {
		s.block(i)
	}
}

// mp4SeekSpan is where in the file the picture's frame at at starts, and the
// keyframe it is decoded from.
func mp4SeekSpan(head []byte, total uint64, at time.Duration) (key, frame uint64, ok bool) {
	video, _, ok := mp4SplitTracks(head, total)
	if !ok {
		return 0, 0, false
	}
	be := binary.BigEndian.Uint32
	mdia := mp4Child(head, video, fourCC("mdia"))
	stbl := mp4Child(head, mp4Child(head, mdia, fourCC("minf")), fourCC("stbl"))
	box := func(name string) []byte { return mp4Child(head, stbl, fourCC(name)).payload(head, 0) }
	mdhd := mp4Child(head, mdia, fourCC("mdhd")).payload(head, 0)
	scaleAt := 12
	if len(mdhd) > 0 && mdhd[0] == 1 {
		scaleAt = 20
	}
	if len(mdhd) < scaleAt+4 {
		return 0, 0, false
	}
	left := uint64(at.Seconds() * float64(be(mdhd[scaleAt:])))
	n := uint64(0) // the frame's index
	for stts := box("stts"); len(stts) >= 16; stts = stts[8:] {
		count, step := uint64(be(stts[8:])), uint64(be(stts[12:]))
		if left < count*step {
			n += left / step
			break
		}
		n, left = n+count, left-count*step
	}
	sizes, err := parseStsz(box("stsz"))
	if err != nil || n >= uint64(len(sizes)) {
		return 0, 0, false
	}
	first := uint64(0)
	if stss := box("stss"); len(stss) >= 8 {
		for keys := stss[8:]; len(keys) >= 4 && uint64(be(keys)) <= n+1; keys = keys[4:] {
			first = uint64(max(be(keys), 1)) - 1
		}
	} else {
		first = n // each frame is a keyframe
	}
	chunks, err := parseStco(box("stco"))
	if co64 := box("co64"); len(co64) > 0 {
		chunks, err = parseCo64(co64)
	}
	if err != nil {
		return 0, 0, false
	}
	stsc, err := parseStsc(box("stsc"))
	if err != nil {
		return 0, 0, false
	}
	samples, _ := buildProgressiveSamples(sizes[:n+1], chunks, stsc)
	if uint64(len(samples)) != n+1 {
		return 0, 0, false
	}
	return samples[first].offset, samples[n].offset, true
}

// startLocked is block index, fetched from now on unless it was: nil past the
// end of the file and once the split failed.
func (s *mp4Split) startLocked(index int64) *mp4Block {
	from := int64(len(s.head)) + index*mp4SplitBlock
	if from >= s.total {
		return nil
	}
	block := s.blocks[index]
	if block == nil {
		if s.failed.Load() || s.playCtx.Err() != nil {
			return nil
		}
		end := min(from+mp4SplitBlock, s.total) - 1
		block = &mp4Block{data: make([]byte, end-from+1), changed: make(chan struct{})}
		s.blocks[index] = block
		go s.fetchBlock(block, index, from, end)
	}
	s.recent = append(slices.DeleteFunc(s.recent, func(i int64) bool { return i == index }), index)
	s.dropLocked()
	return block
}

// done tells that the reader of leaf read block to its end.
func (s *mp4Split) done(block *mp4Block, leaf string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	block.videoDone = block.videoDone || leaf == mp4SplitVideo
	block.audioDone = block.audioDone || leaf == mp4SplitAudio
	s.dropLocked()
}

// soundPast tells that the sound's reader went on to block index. It skips the
// picture, so it seldom reads a block to its very end, as done has it.
func (s *mp4Split) soundPast(index int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, b := range s.blocks {
		b.audioDone = b.audioDone || i < index
	}
	s.dropLocked()
}

// dropLocked lets go of the least recently read blocks past mp4SplitKeep
// that both readers are done with, and of any past mp4SplitKeepApart. A file
// fetched whole stays.
func (s *mp4Split) dropLocked() {
	if s.whole {
		return
	}
	for len(s.recent) > mp4SplitKeep {
		i := slices.IndexFunc(s.recent, func(index int64) bool {
			b := s.blocks[index]
			return b.videoDone && b.audioDone
		})
		if i < 0 {
			if len(s.recent) <= mp4SplitKeepApart {
				return
			}
			i = 0
		}
		delete(s.blocks, s.recent[i])
		s.recent = slices.Delete(s.recent, i, i+1)
	}
}

// nearlyIn tells that the rest of block index comes within mp4SplitLead.
func (s *mp4Split) nearlyIn(index int64, block *mp4Block) {
	s.mu.Lock()
	defer s.mu.Unlock()
	block.soon = true
	if s.whole {
		s.fetchNextLocked()
	} else if block.read {
		s.startLocked(index + 1)
	}
}

// fetchWhole downloads the rest of a file that fits in mp4SplitKeepApart, one
// block after the other, and keeps it. Otherwise each block is a request made
// only some seconds of play before it is needed, and both readers stand still
// for as long as the CDN takes to answer one (#1997).
func (s *mp4Split) fetchWhole() {
	if s.total-int64(len(s.head)) > mp4SplitKeepApart*mp4SplitBlock {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.whole {
		s.whole = true
		s.fetchNextLocked()
	}
}

// fetchNextLocked starts the first block missing, unless one before it is
// still coming in.
func (s *mp4Split) fetchNextLocked() {
	for i := int64(0); ; i++ {
		block := s.blocks[i]
		if block == nil {
			s.startLocked(i)
			return
		}
		if !block.soon {
			return
		}
	}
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
	}()
	idleTimeout := s.blockTimeout
	if idleTimeout <= 0 {
		idleTimeout = mp4SplitRangeTimeout
	}
	offset := 0
	var began time.Time
	got, soon := 0, false
	progress := func(n int) {
		s.route.noteBytes(n)
		if began.IsZero() { // what came with the first read says nothing of the pace
			began = time.Now()
		} else {
			got += n
		}
		// The first packets come in a burst, at no pace of the line's.
		left, took := len(block.data)-block.available, time.Since(began)
		if !soon && (left == 0 || took > mp4SplitLead/5 && took.Seconds()*float64(left) <= mp4SplitLead.Seconds()*float64(got)) {
			soon = true
			s.nearlyIn(index, block)
		}
	}
	if from == int64(len(s.head)) {
		if rest := s.route.takeHeadRest(); rest != nil {
			restCtx, restDL, stopRest := withIdleDeadline(s.playCtx, min(idleTimeout, mp4SplitRestTimeout), 0)
			stop := context.AfterFunc(restCtx, func() { rest.Close() })
			offset, _ = block.fill(rest, 0, func(n int) {
				restDL.bump()
				progress(n)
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
			progress(n)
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
	end   int64 // where body ends
}

func (t *mp4IndexTail) Read(p []byte) (int, error) {
	if t.body == nil {
		r := t.route
		end := min(r.headTotal, mp4SplitMaxHead)
		body, err := r.openMP4Range(t.ctx, t.from, end-1)
		if err != nil {
			return 0, err
		}
		t.body, t.end = body, end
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
