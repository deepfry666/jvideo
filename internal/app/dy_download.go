package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// A save to the download folder of a Douyin post is a job of 下载列表 (#272):
// a video's file, or a 图文 post's folder of pictures. The list is kept in
// douyin-downloads.json beside the settings; a job that was running as the
// app quit comes back 已中断, to retry.

const platformDouyin = "抖音"

type dyDownloadJob struct {
	Platform  string `json:"Platform"` // platformDouyin or platformHongguo
	ID        string `json:"ID"`       // the post's, or the 红果 episode's
	Series    string `json:"Series,omitempty"`
	Author    string `json:"Author"` // the author, or the 红果 series' title
	Title     string `json:"Title"`
	Album     bool   `json:"Album"`
	Dst       string `json:"Dst"`                // the file, or a 图文 post's folder
	CoverURL  string `json:"coverUrl,omitempty"` // video or season cover URL (#473)
	CoverDst  string `json:"coverDst,omitempty"` // target path for poster.jpg or <basename>.jpg
	BVID      string `json:"bvid,omitempty"`     // Bili BVID hint for PGC subtitle lookup
	Completed bool   `json:"Completed"`
	Error     string `json:"Error"`

	v      *dy.Video     // the post as its page loaded it, nil to read it again
	s      *slot         // the post on screen, whose s.saved tells how it went
	task   *downloadTask // linked top-right progress card, nil when suppressed
	cancel context.CancelFunc
	status string
	batch  bool // 下载全部's, saved one after another
	queued bool // a batch's, waiting its turn
	again  bool // 全部重试's: it was in the list before, and stays there when cancelled

	quality string // a 红果 episode's definition, "" for 智能
	toasts  bool   // a 红果 episode saved alone, whose toasts tell how it goes
}

type dyDownloads struct {
	jobs []*dyDownloadJob
	open bool
	file string // "" without a settings file, as in tests

	batch    *dyBatch
	stepping bool          // a batch's next step waits out its gap
	gap      time.Duration // between a batch's steps, batchGap when 0
	fails    int           // a batch's posts failed in a row
	note     string        // how the last batch ended

	saveCover      bool   // persisted: 下载时保存封面 (#473)
	saveDanmakuSub bool   // persisted: 下载时保存字幕与弹幕 (#473)
	danmakuFormat  string // persisted: 弹幕保存格式 "both", "ass", "xml" (#473)
	convertingASS  bool   // batch XML -> ASS conversion running in background (#473)
}

func (a *app) downloadSidecarOpts() downloadSidecarOpts {
	return downloadSidecarOpts{
		SaveCover:      a.dl.saveCover,
		SaveDanmakuSub: a.dl.saveDanmakuSub,
		SaveSubs:       a.subPanel.dlSubs,
		DanmakuFormat:  normalizeDanmakuFormat(a.dl.danmakuFormat),
	}
}

// startBatchConvertDanmakuASS converts existing .xml danmaku files under the
// current download directory into .ass files in a background goroutine (#473).
func (a *app) startBatchConvertDanmakuASS() {
	if a.dl.convertingASS {
		return
	}
	dir, _, _, err := a.resolvedDownloadDir()
	if err != nil {
		a.toast = fmt.Sprintf("弹幕转换失败：%s", err.Error())
		return
	}
	a.dl.convertingASS = true
	go func() {
		converted, skipped, err := convertDirDanmakuXMLToASS(dir)
		a.post(func() {
			a.dl.convertingASS = false
			switch {
			case err != nil && converted == 0:
				a.toast = fmt.Sprintf("弹幕转换失败：%s", err.Error())
			case converted > 0 && skipped > 0:
				a.toast = fmt.Sprintf("已将 %d 个 XML 弹幕转换为 ASS（跳过 %d 个已存在）", converted, skipped)
			case converted > 0:
				a.toast = fmt.Sprintf("已将 %d 个 XML 弹幕转换为 ASS", converted)
			case skipped > 0:
				a.toast = fmt.Sprintf("当前下载目录的 %d 个 XML 弹幕均已有对应 ASS", skipped)
			default:
				a.toast = "当前下载目录没有待转换的 XML 弹幕"
			}
		})
	}()
}

// A batch is 我的喜欢 or 我的收藏 downloaded whole (下载全部): one step at a
// time, batchGap apart, a post saved or the next page read once those before
// are saved, so that Douyin sees a person's pace. A page that fails, as to a
// verification, or batchMaxFails posts failing in a row stop it.
type dyBatch struct {
	platform, from string
	next           dy.Pager[dy.Video]
	fetching       bool
	added, skipped int
}

const (
	batchGap      = 1500 * time.Millisecond
	batchMaxFails = 3
)

func (a *app) loadDyDownloads() {
	d := &a.dl
	d.jobs = nil
	if a.settingsFile == "" {
		return
	}
	d.file = filepath.Join(filepath.Dir(a.settingsFile), "douyin-downloads.json")
	raw, err := os.ReadFile(d.file)
	if err != nil {
		return
	}
	var jobs []*dyDownloadJob
	if err := json.Unmarshal(raw, &jobs); err != nil {
		log.Printf("douyin: read download history: %v", err)
		return
	}
	for _, j := range jobs {
		if j == nil || j.ID == "" || !filepath.IsAbs(j.Dst) {
			continue
		}
		if j.Platform == "" {
			j.Platform = platformDouyin
		}
		if j.Platform == platformDouyin || j.Platform == platformHongguo || j.Platform == platformBili {
			d.jobs = append(d.jobs, j)
		}
	}
}

func (a *app) persistDownloads() {
	d := &a.dl
	if d.file == "" {
		return
	}
	raw, err := json.Marshal(d.jobs)
	if err == nil {
		err = writeFileAtomic(filepath.Dir(d.file), d.file, raw)
	}
	if err != nil {
		a.toast = "无法保存下载任务：" + err.Error()
	}
}

func (d *dyDownloads) find(platform, id string) *dyDownloadJob {
	if id == "" {
		return nil
	}
	i := slices.IndexFunc(d.jobs, func(j *dyDownloadJob) bool { return j.Platform == platform && j.ID == id })
	if i < 0 {
		return nil
	}
	return d.jobs[i]
}

// downloadDstIn returns the destination file (for video) or folder (for 图文)
// of v inside dir.
func downloadDstIn(dir string, v dy.Video) string {
	if v.IsAlbum() {
		return filepath.Join(dir, albumDir(platformDouyin, v))
	}
	return filepath.Join(dir, fileName(platformDouyin, v))
}

// downloadDst resolves the destination path of v in the configured download
// directory (or ~/Downloads by default).
func (a *app) downloadDst(v dy.Video) (string, error) {
	dir, _, _, err := a.resolvedDownloadDir()
	if err != nil {
		return "", err
	}
	return downloadDstIn(dir, v), nil
}

// onDisk reports whether v is at dst already: its file, or a folder with as
// many saved pictures as the album has (ignoring hidden or .part files).
func onDisk(dst string, v dy.Video) bool {
	if !v.IsAlbum() {
		info, err := os.Stat(dst)
		return err == nil && !info.IsDir()
	}
	es, err := os.ReadDir(dst)
	if err != nil {
		return false
	}
	pics := 0
	for _, e := range es {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".part") {
			continue
		}
		pics++
	}
	return pics >= len(v.Album.Photos)
}

// add puts v at the top of the list, as a new job or replacing its old entry.
func (d *dyDownloads) add(platform string, v dy.Video, dst string) *dyDownloadJob {
	if v.ID != "" {
		d.jobs = slices.DeleteFunc(d.jobs, func(j *dyDownloadJob) bool { return j.Platform == platform && j.ID == v.ID })
	}
	vCopy := v
	j := &dyDownloadJob{
		Platform: platform,
		ID:       v.ID,
		Author:   v.Author,
		Title:    v.Desc,
		Album:    v.IsAlbum(),
		Dst:      dst,
		v:        &vCopy,
	}
	d.jobs = append(d.jobs, j)
	return j
}

func (a *app) hasActiveDownload(id string) bool {
	if j := a.dl.find(platformDouyin, id); j != nil && (j.cancel != nil || j.queued) {
		return true
	}
	return false
}

func (a *app) activeDownloadCount() int {
	n := 0
	for _, j := range a.dl.jobs {
		if j.cancel != nil || j.queued {
			n++
		}
	}
	return n
}

// hasActiveDownloads reports whether any download job is running or queued
// (#479), what the top bar's 下载列表 button marks.
func (a *app) hasActiveDownloads() bool {
	return a.dl.batch != nil || a.activeDownloadCount() > 0
}

// canPlayDownloaded reports whether 下载列表 offers 播放 for a completed j
// (#479): a file still on disk, in a mode that is on to play it in.
func (a *app) canPlayDownloaded(j *dyDownloadJob) bool {
	if j == nil || !j.Completed || j.Album || !onDiskFile(j.Dst) {
		return false
	}
	return a.isModeEnabled(onOff(j.Platform == platformBili, modeBili, modeDouyin))
}

// playDownloadedFile plays a completed download in Jvideo itself (#479). A
// Bilibili download opens in the Bili 16:9 player with its local danmaku
// (.xml / .ass) and .srt subtitles; 抖音's and 红果's, portrait, open on the
// 本地 stage as a local file, counted and liked as the 本地 library's are.
func (a *app) playDownloadedFile(j *dyDownloadJob) {
	if j == nil || j.Album {
		return
	}
	if !onDiskFile(j.Dst) {
		a.toast = "本地文件不存在，可能已被移动或删除"
		return
	}
	if j.Platform == platformBili {
		a.biliPlayDownloadedJob(j)
		return
	}
	a.playLocalDownloadedVideo(j.Dst, cmp.Or(j.Title, filepath.Base(j.Dst)), j.Author)
}

// playLocalDownloadedVideo plays a downloaded video file on Douyin's local
// video stage (#479).
func (a *app) playLocalDownloadedVideo(dst, title, author string) {
	if !onDiskFile(dst) {
		a.toast = "本地文件不存在，可能已被移动或删除"
		return
	}
	a.dl.open = false
	if !a.isShortVideo() {
		a.switchMainMode(modeDouyin)
		if !a.isShortVideo() || len(a.pages) == 0 {
			return
		}
	}
	f := localFile{path: dst}
	if info, err := os.Stat(dst); err == nil {
		f.size, f.mod = info.Size(), info.ModTime()
	}
	v := f.video(a.lv.store.Videos[dst], a.lv.files.playURL(dst))
	v.Desc = cmp.Or(strings.TrimSpace(title), v.Desc)
	v.Author = author
	s := &slot{v: v}
	a.open(&page{title: v.Desc, list: []*slot{s}, playing: true, done: true})
}

func (a *app) cancelAllDownloads() {
	d := &a.dl
	if d.batch != nil || slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued }) {
		a.stopBatch("")
	}
	for _, j := range d.jobs {
		if j.cancel != nil {
			j.cancel()
		}
	}
}

// cancelAllActiveTransfers cancels all 下载列表 jobs/batches as well as
// standalone overlay transfers (single-photo and live-photo clip downloads).
func (a *app) cancelAllActiveTransfers() {
	a.cancelAllDownloads()
	for _, t := range a.downloads {
		if t != nil && t.state == dlRunning && t.cancel != nil {
			t.cancel()
		}
	}
}

// save downloads s to the configured download folder at the quality chosen, as
// a job of 下载列表, from the shortcut or direct callers. A post already
// downloading is left to go on.
func (a *app) save(s *slot) {
	if s == nil || s.v.Live != nil {
		return
	}
	a.startPostDownload(s, "")
}

// startPostDownload starts a full-post (video or full album) download for s in
// dir (or the configured download directory when dir is ""), registering it in
// 下载列表 and deduplicating active downloads of the same post.
func (a *app) startPostDownload(s *slot, dir string) {
	if s == nil || s.v.Live != nil {
		return
	}
	if s.saved == "保存中…" || a.hasActiveDownload(s.v.ID) {
		a.toast = "已在下载列表中"
		return
	}
	if !s.v.IsAlbum() && a.c == nil {
		a.toast = "抖音还没准备好"
		return
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		var err error
		dir, _, _, err = a.resolvedDownloadDir()
		if err != nil {
			s.saved = "下载失败：" + err.Error()
			a.toast = s.saved
			return
		}
	}
	dir = filepath.Clean(dir)
	dst := downloadDstIn(dir, s.v)
	j := a.dl.add(platformDouyin, s.v, dst)
	j.s = s
	a.runDownload(j)
}

// downloadKey handles the 下载 shortcut: saves the post showing immediately
// once its video has loaded.
func (a *app) downloadKey(s *slot) {
	if s == nil {
		return
	}
	switch {
	case s.v.Live != nil:
		a.indicate("直播不能下载", "")
	case s.saved == "保存中…" || a.hasActiveDownload(s.v.ID):
		a.toast = "已在下载列表中"
	case !canSave(s):
		a.indicate("视频还没加载好", "")
	default:
		a.save(s)
	}
}

// dyClient is what a download job fetches through.
type dyClient struct {
	video     func(id string) (dy.Video, error)
	download  func(ctx context.Context, u, dst string, onProgress func(dy.DownloadProgress)) error
	savePhoto func(ctx context.Context, u, dir string) (string, []byte, error)
	image     func(u string) ([]byte, error)                                             // cover sidecar fetch (#473)
	danmaku   func(videoID string, length, from, to time.Duration) ([]dy.Danmaku, error) // danmaku sidecar fetch (#473)
}

func (a *app) dyDownloadClient() (dyClient, error) {
	if a.c == nil {
		return dyClient{}, errors.New("抖音还没准备好")
	}
	videoFn := a.c.Video
	if a.fetchVideo != nil {
		videoFn = a.fetchVideo
	}
	return dyClient{
		video:     videoFn,
		download:  a.c.DownloadWithProgress,
		savePhoto: a.saveImageToTemp,
		image:     a.c.Image,
		danmaku:   a.c.Danmaku,
	}, nil
}

// downloadProgress formats a video download's status line for 下载列表.
func downloadProgress(done, total int64) string {
	switch {
	case total > 0:
		pct := int(min(100, done*100/total))
		return fmt.Sprintf("下载中 %d%%（%s / %s）", pct, formatBytes(done), formatBytes(total))
	case done > 0:
		return "下载中 " + formatBytes(done)
	default:
		return "下载中…"
	}
}

// saveAlbumPhotos streams ps (pictures from+0.. of an album of n) into dir
// using savePhoto (which enforces the 64 MiB limit and cleans up temp files on
// cancel/error). onSaved is called after each picture is renamed into place.
func saveAlbumPhotos(
	ctx context.Context,
	savePhoto func(ctx context.Context, u, dir string) (string, []byte, error),
	dir string,
	ps []dy.Photo,
	n, from int,
	onSaved func(saved int),
) (int, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	saved := 0
	for i, ph := range ps {
		if err := ctx.Err(); err != nil {
			return saved, err
		}
		var tmpPath string
		var head []byte
		var used string
		var err error
		for _, candidate := range []string{photoSource(ph), ph.FallbackURL, ph.URL} {
			if candidate == "" || candidate == used {
				continue
			}
			used = candidate
			if tmpPath, head, err = savePhoto(ctx, candidate, dir); err == nil {
				break
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, dy.ErrImageTooLarge) || ctx.Err() != nil {
				break
			}
		}
		if err == nil && ctx.Err() != nil {
			_ = os.Remove(tmpPath)
			err = ctx.Err()
		}
		if err == nil {
			dst := filepath.Join(dir, photoName(n, from+i, guessImageExt(used, head)))
			if err = os.Rename(tmpPath, dst); err != nil {
				_ = os.Remove(tmpPath)
			}
		}
		if err != nil {
			return saved, err
		}
		saved++
		if onSaved != nil {
			onSaved(saved)
		}
	}
	return saved, nil
}

// runDownload starts j: the post is fetched again if its in-memory copy is
// gone (e.g. after a restart), then its video or pictures are saved.
func (a *app) runDownload(j *dyDownloadJob) {
	if j == nil {
		return
	}
	if j.Platform == platformHongguo {
		a.hgRunDownload(j)
		return
	}
	if j.Platform == platformBili {
		a.biliRunDownload(j)
		return
	}
	if j.cancel != nil {
		return
	}
	client, clientErr := a.dyDownloadClient()
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel, j.queued, j.status, j.Completed, j.Error = cancel, false, "正在准备下载…", false, ""
	s, v, quality, dst, id, album, platform := j.s, j.v, a.quality, j.Dst, j.ID, j.Album, j.Platform
	sidecarOpts := a.downloadSidecarOpts()
	dir := filepath.Dir(dst)
	dirLabel := a.dirDisplayLabel(dir)
	if s != nil {
		s.saved = "保存中…"
	}
	var task *downloadTask
	if !j.batch {
		kind := downloadVideo
		revealFile := true
		itemsTotal := 0
		if album {
			kind = downloadAlbumAll
			revealFile = false
			if v != nil && v.IsAlbum() {
				itemsTotal = len(v.Album.Photos)
			}
		}
		task = a.registerDownload(&downloadTask{
			slot:       s,
			job:        j,
			kind:       kind,
			title:      filepath.Base(dst),
			dir:        dir,
			dirLabel:   dirLabel,
			destPath:   dst,
			revealFile: revealFile,
			startedAt:  a.downloadNow(),
			total:      -1,
			itemsTotal: itemsTotal,
			state:      dlRunning,
			cancel:     cancel,
		})
		j.task = task
	}
	a.persistDownloads()

	go func() {
		defer cancel()
		saved := 0
		err := func() error {
			if clientErr != nil {
				return clientErr
			}
			if v == nil {
				got, err := client.video(id)
				if err != nil {
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				v = &got
			}
			if album {
				if !v.IsAlbum() {
					return errors.New("这个图文已经没有图片了")
				}
				ps := v.Album.Photos
				if task != nil {
					total := len(ps)
					a.post(func() {
						if task.state == dlRunning {
							task.itemsTotal = total
						}
					})
				}
				var err error
				saved, err = saveAlbumPhotos(ctx, client.savePhoto, dst, ps, len(ps), 0, func(n int) {
					status := fmt.Sprintf("已存 %d/%d 张", n, len(ps))
					a.post(func() {
						if j.cancel != nil {
							j.status = status
						}
						if task != nil && task.state == dlRunning {
							task.itemsDone = n
						}
					})
				})
				if err == nil && sidecarOpts.SaveCover && client.image != nil {
					saveCoverSidecar(ctx, filepath.Join(dst, "poster.jpg"), cmp.Or(v.Poster, v.Cover), func(_ context.Context, u string) ([]byte, error) {
						return client.image(u)
					})
				}
				return err
			}
			u := videoQuality(*v, quality).URL
			if u == "" {
				return errors.New("没有可下载的视频地址")
			}
			shown := ""
			err := client.download(ctx, u, dst, func(p dy.DownloadProgress) {
				status := downloadProgress(p.Downloaded, p.Total)
				statusChanged := status != shown
				if statusChanged {
					shown = status
				}
				if task != nil {
					task.atomicDownloaded.Store(p.Downloaded)
					task.atomicTotal.Store(p.Total)
					if task.progressPending.CompareAndSwap(false, true) || statusChanged {
						a.post(func() {
							task.progressPending.Store(false)
							if j.cancel != nil {
								j.status = status
							}
							if task.state == dlRunning {
								task.updateBytes(a.downloadNow(), task.atomicDownloaded.Load(), task.atomicTotal.Load())
							}
						})
					}
				} else if statusChanged {
					a.post(func() {
						if j.cancel != nil {
							j.status = status
						}
					})
				}
			})
			if err == nil && ctx.Err() != nil {
				_ = os.Remove(dst)
				return ctx.Err()
			}
			if err == nil {
				saveDySidecars(ctx, client, *v, dst, sidecarOpts)
			}
			return err
		}()
		cancelled := err != nil && (errors.Is(err, context.Canceled) || ctx.Err() != nil)
		if err != nil && !cancelled {
			log.Printf("douyin: download %s %s: %v", platform, id, err)
		}
		a.post(func() {
			j.cancel, j.status, j.v, j.s, j.task = nil, "", nil, nil, nil
			j.Completed = err == nil
			if err != nil && !cancelled {
				j.Error = err.Error()
			}
			if task != nil {
				switch {
				case cancelled:
					task.state = dlCanceled
					a.removeDownloadTask(task)
				case err != nil:
					task.state = dlFailed
					task.errText = err.Error()
				default:
					if album {
						task.itemsDone = saved
					} else {
						if dl := task.atomicDownloaded.Load(); dl > task.downloaded {
							task.downloaded = dl
						}
						if tot := task.atomicTotal.Load(); tot > 0 {
							task.total = tot
						} else if task.downloaded > 0 {
							task.total = task.downloaded
						}
					}
					task.state = dlDone
				}
			}
			var savedMsg string
			switch {
			case err == nil && album:
				savedMsg = fmt.Sprintf("已存到 %s/%s（%d 张）", dirLabel, filepath.Base(dst), saved)
			case err == nil:
				savedMsg = "已存到 " + dirLabel + "/" + filepath.Base(dst)
			case cancelled:
				savedMsg = ""
			default:
				savedMsg = "下载失败：" + err.Error()
			}
			if s != nil {
				s.saved = savedMsg
			}
			if s != nil || !j.batch {
				a.toast = onOff(cancelled, "已取消下载", savedMsg)
			}
			if d := &a.dl; j.batch && d.batch != nil && !cancelled {
				d.fails = onOff(err == nil, 0, d.fails+1)
				if d.fails >= batchMaxFails {
					a.stopBatch(fmt.Sprintf("连续 %d 个下载失败，批量下载已暂停", d.fails))
				}
			}
			a.persistDownloads()
			a.pumpBatch()
		})
	}()
}

// retryDownloadJob restarts job as a standalone download, refusing to launch a
// duplicate transfer if the same post is already active or queued, and
// re-attaching job to 下载列表 if it was previously cleared.
func (a *app) retryDownloadJob(job *dyDownloadJob, slot *slot) {
	if job == nil {
		return
	}
	if job.cancel != nil || job.queued {
		a.toast = "已在下载列表中"
		return
	}
	if existing := a.dl.find(cmp.Or(job.Platform, platformDouyin), job.ID); existing != nil && (existing.cancel != nil || existing.queued) {
		a.toast = "已在下载列表中"
		return
	}
	if !slices.Contains(a.dl.jobs, job) {
		if job.ID != "" {
			a.dl.jobs = slices.DeleteFunc(a.dl.jobs, func(existing *dyDownloadJob) bool {
				return existing.Platform == job.Platform && existing.ID == job.ID && existing.cancel == nil && !existing.queued
			})
		}
		a.dl.jobs = append(a.dl.jobs, job)
	}
	if slot != nil {
		slot.saved = ""
	}
	job.batch = false
	job.s = slot
	a.runDownload(job)
}

// downloadAll is 下载全部 of 我的 from (喜欢 or 收藏): every post of it not in
// the download folder yet saved, one after another.
func (a *app) downloadAll(from string) {
	p := a.mine[from]
	if p == nil || p.restart == nil {
		a.dl.open = true
		return
	}
	a.startDownloadBatch(from, p.restart())
}

func (a *app) startDownloadBatch(from string, next dy.Pager[dy.Video]) {
	d := &a.dl
	d.open = true
	if d.batch != nil {
		return
	}
	d.batch = &dyBatch{platform: platformDouyin, from: from, next: next}
	d.note, d.fails = "", 0
	a.pumpBatch()
}

// pumpBatch takes the batch's next step a gap on, unless a post of it is
// saving or a step is already on its way: the next post waiting, else the
// next page.
func (a *app) pumpBatch() {
	d := &a.dl
	saving := slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return j.batch && j.cancel != nil })
	waiting := slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued })
	if d.stepping || saving || !waiting && (d.batch == nil || d.batch.fetching) {
		return
	}
	d.stepping = true
	gap := cmp.Or(d.gap, batchGap)
	go func() {
		time.Sleep(gap)
		a.post(func() {
			d.stepping = false
			a.batchStep()
		})
	}()
}

func (a *app) batchStep() {
	d := &a.dl
	if i := slices.IndexFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued }); i >= 0 {
		a.runDownload(d.jobs[i])
		return
	}
	b := d.batch
	if b == nil || b.fetching {
		return
	}
	b.fetching = true
	next := b.next
	go func() {
		vs, err := next()
		a.post(func() {
			b.fetching = false
			if d.batch != b { // 全部取消
				return
			}
			if err != nil {
				a.stopBatch("批量下载已暂停：" + err.Error())
				return
			}
			if len(vs) == 0 {
				d.batch = nil
				d.note = fmt.Sprintf("「%s」已全部加入：新下载 %d 个，跳过 %d 个已下载的", b.from, b.added, b.skipped)
			}
			for _, v := range vs {
				if v.Live != nil {
					continue
				}
				dst, err := a.downloadDst(v)
				if err != nil {
					a.stopBatch("批量下载已暂停：" + err.Error())
					return
				}
				if j := d.find(b.platform, v.ID); j != nil && (j.Completed || j.cancel != nil || j.queued) || onDisk(dst, v) {
					b.skipped++
					continue
				}
				j := d.add(b.platform, v, dst)
				j.batch, j.queued = true, true
				b.added++
			}
			a.persistDownloads()
			a.pumpBatch()
		})
	}()
}

// retryDownloads queues every download that failed or was cut short, to save
// one after another (#1778).
func (a *app) retryDownloads() {
	for _, j := range a.dl.jobs {
		if j.stopped() {
			j.batch, j.queued, j.again = true, true, true
		}
	}
	a.pumpBatch()
}

// stopped reports whether j ended without its file.
func (j *dyDownloadJob) stopped() bool { return j.cancel == nil && !j.queued && !j.Completed }

// stopBatch ends the batch with note: its posts waiting leave the list, but
// for those 全部重试 queued, and the one saving goes on.
func (a *app) stopBatch(note string) {
	d := &a.dl
	d.batch, d.note, d.fails = nil, note, 0
	d.jobs = slices.DeleteFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued && !j.again })
	for _, j := range d.jobs {
		j.queued = false
	}
	if note != "" {
		a.toast = note
	}
	a.persistDownloads()
}

// state is what 下载列表 says of j.
func (j *dyDownloadJob) state() string {
	switch {
	case j.cancel != nil:
		return j.status
	case j.queued:
		return "等待中"
	case j.Completed:
		return "已完成"
	case j.Error != "":
		return "下载失败：" + j.Error
	}
	return "已中断"
}

var revealLabel = onOff(runtime.GOOS == "darwin", "在访达中显示", "在资源管理器中显示")

// downloadsDialog is 下载列表: the jobs, the latest first, each to cancel,
// retry or show in its folder.
func (a *app) downloadsDialog(c *ui.Context) {
	d := &a.dl
	if !d.open {
		return
	}
	w, h := c.Size()
	panelW, panelH := float32(660), float32(540)
	if w > 0 {
		panelW = min(panelW, max(280, w-32))
	}
	if h > 0 {
		panelH = min(panelH, max(240, h-32))
	}
	ui.DialogBase(c.Key("dy-downloads"), &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(panelW).Height(panelH).Radius(16).Padding(20).Gap(10).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("下载列表"))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).Background(ui.Transparent).Grow(1).MinHeight(0).Gap(10).Children(func() {
			ui.Row(c.Key("dy-downloads-head")).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, tl("下载列表")).FontSize(17).FontWeight(700).TextColor(pal.strong).Grow(1)
				active := func(j *dyDownloadJob) bool { return j.cancel != nil || j.queued }
				if slices.ContainsFunc(d.jobs, (*dyDownloadJob).stopped) &&
					ui.Button(c.Key("dy-downloads-retry"), tl("全部重试")).Tooltip(tl("重新下载所有失败和已中断的任务")).Clicked() {
					a.retryDownloads()
				}
				if (d.batch != nil || slices.ContainsFunc(d.jobs, active)) && ui.Button(c.Key("dy-downloads-stop"), tl("全部取消")).Clicked() {
					a.cancelAllDownloads()
				}
				if slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return !active(j) }) &&
					ui.Button(c.Key("dy-downloads-clear"), tl("清除记录")).Clicked() {
					d.jobs = slices.DeleteFunc(d.jobs, func(j *dyDownloadJob) bool { return !active(j) })
					a.persistDownloads()
				}
				if iconButton(c.Key("dy-downloads-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
					d.open = false
				}
			})
			if b := d.batch; b != nil {
				ui.Text(c, tl(fmt.Sprintf("正在批量下载「%s」：已加入 %d 个，跳过 %d 个已下载的", b.from, b.added, b.skipped))).TextColor(pal.muted).FontSize(13)
			} else if d.note != "" {
				ui.Text(c, tl(d.note)).TextColor(pal.muted).FontSize(13).MaxLines(2)
			}
			if len(d.jobs) == 0 {
				ui.Text(c, tl("还没有下载任务")).TextColor(pal.muted)
			}
			ui.Scroll(c.Key("dy-downloads-list")).Grow(1).MinHeight(0).Children(func() {
				for i := len(d.jobs) - 1; i >= 0; i-- {
					j := d.jobs[i]
					key := fmt.Sprintf("%s:%s:%d", j.Platform, j.ID, i)
					if j.ID != "" {
						key = j.Platform + ":" + j.ID
					}
					ui.Row(c.Key(key)).Gap(10).Padding(10, 0).AlignItems(ui.Center).Children(func() {
						ui.Column(c.Key("info")).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Text(c, tl(cmp.Or(strings.TrimSpace(j.Title), strings.TrimSpace(j.Author), j.ID, filepath.Base(j.Dst)))).TextColor(pal.strong).SingleLine()
							ui.Text(c, tl(filepath.Base(j.Dst))).TextColor(pal.muted).FontSize(12).SingleLine()
							ui.Text(c, tl(j.state())).TextColor(pal.muted).FontSize(12).MaxLines(2)
						})
						switch {
						case j.cancel != nil:
							if ui.Button(c.Key(key+":cancel"), tl("取消")).Clicked() {
								j.cancel()
							}
						case j.queued:
							if ui.Button(c.Key(key+":cancel"), tl("取消")).Clicked() {
								j.queued = false
								a.persistDownloads()
								a.pumpBatch()
							}
						case j.Completed:
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								if a.canPlayDownloaded(j) && ui.Button(c.Key(key+":play"), tl("播放")).Clicked() {
									a.playDownloadedFile(j)
								}
								if ui.Button(c.Key(key+":reveal"), tl(revealLabel)).Clicked() {
									a.openDownloadPath(j.Dst, true)
								}
							})
						default:
							if ui.Button(c.Key(key+":retry"), tl("重试")).Clicked() {
								a.retryDownloadJob(j, nil)
							}
						}
					})
				}
			})
		})
	})
}

// saveDySidecars writes optional cover (<basename>.jpg), subtitles
// (<basename>.<lang>.srt), and Douyin danmaku (<basename>.xml) beside a
// downloaded Douyin/TikTok video. Best-effort: errors are logged only.
func saveDySidecars(ctx context.Context, client dyClient, v dy.Video, dst string, opts downloadSidecarOpts) {
	if opts.SaveCover {
		coverURL := cmp.Or(v.Poster, v.Cover)
		if coverURL != "" && client.image != nil {
			saveCoverSidecar(ctx, videoSidecarBase(dst)+".jpg", coverURL, func(_ context.Context, u string) ([]byte, error) {
				return client.image(u)
			})
		}
	}
	if !opts.SaveDanmakuSub && !opts.SaveSubs || ctx.Err() != nil {
		return
	}
	if len(v.Subtitles) > 0 {
		usedLang := map[string]int{}
		for _, tr := range v.Subtitles {
			if tr.URL == "" || ctx.Err() != nil {
				continue
			}
			sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			req, err := http.NewRequestWithContext(sctx, http.MethodGet, tr.URL, nil)
			if err != nil {
				cancel()
				continue
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				cancel()
				log.Printf("douyin: subtitle fetch %s: %v", tr.URL, err)
				continue
			}
			raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			resp.Body.Close()
			cancel()
			if rerr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
				continue
			}
			cues := parseWebVTTToSRT(raw)
			if len(cues) == 0 {
				continue
			}
			lang := sanitizeLangCode(tr.Lang)
			usedLang[lang]++
			if usedLang[lang] > 1 {
				lang = fmt.Sprintf("%s-%d", lang, usedLang[lang])
			}
			writeSRTSidecar(dst, lang, cues)
		}
	}
	if opts.SaveDanmakuSub && client.danmaku != nil && v.ID != "" && v.Duration > 0 && ctx.Err() == nil {
		dms, err := client.danmaku(v.ID, v.Duration, 0, v.Duration)
		if err != nil {
			log.Printf("douyin: danmaku fetch %s: %v", v.ID, err)
			return
		}
		if len(dms) > 0 {
			entries := make([]danmakuXMLEntry, 0, len(dms))
			for _, d := range dms {
				entries = append(entries, danmakuXMLEntry{
					At:    d.At,
					Mode:  1,
					Color: 0xFFFFFF,
					Text:  d.Text,
				})
			}
			writeDanmakuSidecars(dst, 0, entries, opts.DanmakuFormat, v.H > v.W)
		}
	}
}
