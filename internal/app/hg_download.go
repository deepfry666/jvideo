package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/media"
)

// A 红果 episode saved to the download folder (#315) is a job of 下载列表 as
// a 抖音 post is, its platform platformHongguo: <下载>/<剧名>/第001集.mp4. It
// is what the player plays, as the player gets it: ResolvePlayback's
// address, decrypted and put together by the loopback proxy, which only
// episodes the account may watch have.

const platformHongguo = "红果"

// hgFileName is s as a file or folder name on Windows and macOS: without
// the characters either forbids, trailing dots and spaces, or the name of
// a Windows device, at most 80 characters.
func hgFileName(s string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' || r == 0x7f {
			return '_'
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	name = strings.TrimRight(name, ". ")
	device, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch device {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "_" + name
	}
	if name == "" {
		return "红果短剧"
	}
	return name
}

// hgEpisodeDst is where episode num of a series of total goes: a folder of
// the series' title in the download directory, 第001集.mp4 in it.
func (a *app) hgEpisodeDst(title string, num, total int) (string, error) {
	dir, _, _, err := a.resolvedDownloadDir()
	if err != nil {
		return "", err
	}
	width := max(3, len(strconv.Itoa(total)))
	return filepath.Join(dir, hgFileName(title), "第"+fmt.Sprintf("%0*d", width, num)+"集.mp4"), nil
}

// addHG puts episode ep of series at the top of the list, as add does.
func (d *dyDownloads) addHG(series hg.Series, ep hg.Episode, num int, dst, quality string) *dyDownloadJob {
	d.jobs = slices.DeleteFunc(d.jobs, func(j *dyDownloadJob) bool { return j.Platform == platformHongguo && j.ID == ep.ID })
	coverURL := strings.TrimSpace(series.CoverURL)
	if coverURL == "" {
		coverURL = strings.TrimSpace(ep.CoverURL)
	}
	j := &dyDownloadJob{
		Platform: platformHongguo,
		ID:       ep.ID,
		Series:   series.ID,
		Author:   series.Title,
		Title:    fmt.Sprintf("%s 第%d集", series.Title, num),
		Dst:      dst,
		CoverURL: coverURL,
		CoverDst: filepath.Join(filepath.Dir(dst), "poster.jpg"),
		quality:  quality,
	}
	d.jobs = append(d.jobs, j)
	return j
}

func onDiskFile(dst string) bool {
	_, err := os.Stat(dst)
	return err == nil
}

// hgDownload is 下载这一集: episode idx of hp saved to the download directory
// at the definition it plays in, a toast and progress card telling how far it is.
func (a *app) hgDownload(hp *hgPlayer, idx int) {
	if hp == nil || hp.series.ID == "" || idx < 0 || idx >= len(hp.episodes) {
		a.indicate("这一集还没加载好", "")
		return
	}
	ep := hp.episodes[idx]
	if j := a.dl.find(platformHongguo, ep.ID); j != nil && (j.cancel != nil || j.queued) {
		a.toast = "已在下载列表中"
		return
	}
	dst, err := a.hgEpisodeDst(hp.series.Title, hp.episodeNumber(idx), len(hp.episodes))
	if err != nil {
		a.toast = "下载失败：" + err.Error()
		return
	}
	if onDiskFile(dst) {
		a.toast = "已下载过：" + a.hgShownPath(dst)
		return
	}
	j := a.dl.addHG(hp.series, ep, hp.episodeNumber(idx), dst, hp.quality)
	j.toasts = true
	a.runDownload(j)
}

// hgDownloadAll is 下载全部 of the 选集 drawer: every episode of hp not
// downloaded yet, one after another as 下载全部 of 我的喜欢 goes.
func (a *app) hgDownloadAll(hp *hgPlayer) {
	if hp == nil {
		return
	}
	a.hgQueueEpisodes(hp.series, hp.episodes, indexes(len(hp.episodes)), hp.quality)
}

// hgQueueEpisodes queues the episodes at picks of eps, all of series', but
// those saved or on their way already.
func (a *app) hgQueueEpisodes(series hg.Series, eps []hg.Episode, picks []int, quality string) {
	if series.ID == "" || len(picks) == 0 {
		return
	}
	if _, _, running := a.dl.hgBatch(series.ID); !running { // the last batch's are not of this one's count
		for _, j := range a.dl.jobs {
			if j.Platform == platformHongguo && j.Series == series.ID {
				j.batch = false
			}
		}
	}
	added, skipped := 0, 0
	for _, i := range picks {
		ep, num := eps[i], hgEpisodeNumber(eps, i)
		dst, err := a.hgEpisodeDst(series.Title, num, len(eps))
		if err != nil {
			a.toast = "下载失败：" + err.Error()
			return
		}
		if j := a.dl.find(platformHongguo, ep.ID); j != nil && (j.cancel != nil || j.queued) || onDiskFile(dst) {
			skipped++
			continue
		}
		j := a.dl.addHG(series, ep, num, dst, quality)
		j.batch, j.queued = true, true
		added++
	}
	a.persistDownloads()
	if added == 0 {
		a.toast = fmt.Sprintf("「%s」的 %d 集都已下载过", series.Title, skipped)
		return
	}
	a.toast = fmt.Sprintf("「%s」已加入 %d 集，跳过 %d 集已下载的", series.Title, added, skipped)
	a.pumpBatch()
}

// indexes is 0 to n-1.
func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// hgBatch is how far series' 下载全部 is: done of n, while one of it
// waits or saves.
func (d *dyDownloads) hgBatch(series string) (done, n int, running bool) {
	for _, j := range d.jobs {
		if j.Platform != platformHongguo || j.Series != series || !j.batch {
			continue
		}
		n++
		if j.cancel != nil || j.queued {
			running = true
		} else {
			done++
		}
	}
	return done, n, running
}

// hgCancelAll stops series' 下载全部: the episode saving and those waiting.
func (a *app) hgCancelAll(series string) {
	for _, j := range a.dl.jobs {
		if j.Platform != platformHongguo || j.Series != series || !j.batch {
			continue
		}
		j.queued = false
		if j.cancel != nil {
			j.cancel()
		}
	}
	a.persistDownloads()
}

// hgDownloadButton is the player bar's 下载这一集, lit while it saves.
func (a *app) hgDownloadButton(c *ui.Context, hp *hgPlayer) {
	saving := false
	if ep, ok := hp.currentEpisode(); ok {
		j := a.dl.find(platformHongguo, ep.ID)
		saving = j != nil && (j.cancel != nil || j.queued)
	}
	label := onOff(saving, "这一集下载中", "下载这一集")
	if iconButton(c.Key("hg-download"), iconDownload, 16, onOff(saving, vid.accent, white), label).Clicked() {
		a.hgDownload(hp, hp.epIdx)
	}
}

// hgDownloadAllPill is the 选集 drawer's 下载全部, which shows how far it
// is while it saves and stops it when pressed again.
func (a *app) hgDownloadAllPill(c *ui.Context, hp *hgPlayer) {
	if hp.series.ID == "" || len(hp.episodes) == 0 {
		return
	}
	done, n, running := a.dl.hgBatch(hp.series.ID)
	label := "下载全部"
	if running {
		label = fmt.Sprintf("下载中 %d/%d · 取消", done, n)
	}
	b := ui.ButtonBase(c.Key("hg-drawer-download")).Height(26).PaddingX(10).Gap(4).Radius(13).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	if running {
		b.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.45))
	} else {
		b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
	}
	b.Children(func() {
		ui.Icon(c, iconDownload).Size(12, 12).TextColor(onOff(running, pal.accent, pal.muted))
		ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(onOff(running, pal.accent, pal.text)).SingleLine()
	})
	if b.Clicked() {
		if running {
			a.hgCancelAll(hp.series.ID)
			a.toast = "已取消下载全部"
		} else {
			a.hgDownloadAll(hp)
		}
	}
}

// hgShownPath is dst as a toast names it: 下载/<剧名>/第001集.mp4.
func (a *app) hgShownPath(dst string) string {
	seriesDir := filepath.Dir(dst)
	rootLabel := a.dirDisplayLabel(filepath.Dir(seriesDir))
	return rootLabel + "/" + filepath.Base(seriesDir) + "/" + filepath.Base(dst)
}

// hgRunDownload starts j, a 红果 episode: its address resolved again, as it
// expires, then the stream saved through the loopback proxy.
func (a *app) hgRunDownload(j *dyDownloadJob) {
	if j == nil || j.cancel != nil {
		return
	}
	var svc hg.Service
	var expose func(context.Context, string, media.StreamOptions, bool) (string, func(), error)
	if a.hg != nil {
		svc = a.hg.svc
		expose = a.hg.exposeStream
	}
	if expose == nil {
		expose = media.ExposeProxy
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel, j.queued, j.status, j.Completed, j.Error = cancel, false, "正在解析播放地址…", false, ""
	id, dst, quality, toasts, series := j.ID, j.Dst, j.quality, j.toasts, j.Author
	seriesID, coverURL, coverDst := j.Series, j.CoverURL, j.CoverDst
	sidecarOpts := a.downloadSidecarOpts()
	shownPath := a.hgShownPath(dst)
	var task *downloadTask
	if !j.batch {
		dir := filepath.Dir(dst)
		dirLabel := a.dirDisplayLabel(filepath.Dir(dir)) + "/" + filepath.Base(dir)
		task = a.registerDownload(&downloadTask{
			job:        j,
			kind:       downloadVideo,
			title:      cmp.Or(strings.TrimSpace(j.Title), filepath.Base(dst)),
			dir:        dir,
			dirLabel:   dirLabel,
			destPath:   dst,
			revealFile: true,
			startedAt:  a.downloadNow(),
			total:      -1,
			state:      dlRunning,
			cancel:     cancel,
		})
		j.task = task
	}
	a.persistDownloads()
	shown := ""
	onProgress := func(done, total int64) {
		status := downloadProgress(done, total)
		statusChanged := status != shown
		if statusChanged {
			shown = status
		}
		if task != nil {
			task.atomicDownloaded.Store(done)
			task.atomicTotal.Store(total)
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
	}
	go func() {
		defer cancel()
		err := hgSaveEpisode(ctx, svc, expose, id, quality, dst, onProgress)
		if err == nil && ctx.Err() == nil {
			hgSaveEpisodeSidecars(ctx, svc, seriesID, id, dst, coverURL, coverDst, sidecarOpts)
		}
		cancelled := err != nil && (errors.Is(err, context.Canceled) || ctx.Err() != nil)
		if err != nil && !cancelled {
			log.Printf("hongguo: download %s: %v", id, err)
		}
		a.post(func() {
			j.cancel, j.status, j.task = nil, "", nil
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
					if dl := task.atomicDownloaded.Load(); dl > task.downloaded {
						task.downloaded = dl
					}
					if tot := task.atomicTotal.Load(); tot > 0 {
						task.total = tot
					} else if task.downloaded > 0 {
						task.total = task.downloaded
					}
					task.state = dlDone
				}
			}
			if toasts || !j.batch {
				said := "已存到 " + shownPath
				switch {
				case cancelled:
					said = "已取消下载"
				case err != nil:
					said = "下载失败：" + err.Error()
				}
				a.toast = said
			}
			if j.batch && !cancelled {
				if _, _, running := a.dl.hgBatch(j.Series); !running {
					saved, failed := 0, 0
					for _, o := range a.dl.jobs {
						if o.Platform == platformHongguo && o.Series == j.Series && o.batch {
							saved += onOff(o.Completed, 1, 0)
							failed += onOff(o.Error != "", 1, 0)
						}
					}
					a.toast = fmt.Sprintf("「%s」下载完成：%d 集，失败 %d 集", series, saved, failed)
				}
			}
			a.persistDownloads()
			a.pumpBatch()
		})
	}()
}

// hgSaveEpisode saves episode id to dst as the player gets it: the first
// address of the definition chosen that saves whole, progress told how far.
func hgSaveEpisode(
	ctx context.Context,
	svc hg.Service,
	expose func(context.Context, string, media.StreamOptions, bool) (string, func(), error),
	id, quality, dst string,
	progress func(done, total int64),
) error {
	if svc == nil {
		return errors.New("红果还没准备好，切到红果短剧后再重试")
	}
	rctx, rcancel := context.WithTimeout(ctx, hgRequestTimeout)
	pb, err := svc.ResolvePlayback(rctx, id)
	rcancel()
	if err != nil {
		return err
	}
	var key []byte
	if pb.Protected {
		if key, err = hg.DecodeKeyHex(pb.KeyHex); err != nil {
			return err
		}
	}
	cands := hgCandidates(pb, quality, key)
	if len(cands) == 0 {
		return errors.New("这一集没有可下载的播放地址")
	}
	for _, cand := range cands {
		opts := media.StreamOptions{Client: svc.MediaClient(), DASH: cand.dash}
		if cand.dash == nil {
			opts.DecryptKey = key
		}
		var u string
		var release func()
		if u, release, err = expose(ctx, cand.url, opts, true); err == nil {
			err = saveStream(ctx, u, dst, progress)
			release()
		}
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

// saveStream saves what u serves to dst through dst.part, renamed to dst
// once whole and removed otherwise: a file at dst is always a whole one.
func saveStream(ctx context.Context, u, dst string, progress func(done, total int64)) (err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("播放地址返回 HTTP %d", resp.StatusCode)
	}
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(part)
		}
	}()
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err = f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return rerr
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if total > 0 && done != total {
		return fmt.Errorf("只收到 %d / %d 字节: %w", done, total, io.ErrUnexpectedEOF)
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(part, dst)
}

// hgSaveEpisodeSidecars saves an optional series poster.jpg and episode
// danmaku .xml alongside a completed Hongguo episode download. Best-effort:
// failures are logged and never fail the video download.
func hgSaveEpisodeSidecars(ctx context.Context, svc hg.Service, seriesID, epID, dst, coverURL, coverDst string, opts downloadSidecarOpts) {
	if svc == nil || ctx.Err() != nil {
		return
	}
	if opts.SaveCover {
		if coverDst == "" {
			coverDst = filepath.Join(filepath.Dir(dst), "poster.jpg")
		}
		if coverURL == "" && seriesID != "" && !onDiskFile(coverDst) {
			rctx, rcancel := context.WithTimeout(ctx, hgRequestTimeout)
			det, err := svc.GetSeries(rctx, seriesID)
			rcancel()
			if err == nil {
				coverURL = strings.TrimSpace(det.CoverURL)
			}
		}
		if coverURL != "" {
			saveCoverSidecar(ctx, coverDst, coverURL, svc.Image)
		}
	}
	if opts.SaveDanmakuSub && ctx.Err() == nil {
		entries := hgFetchEpisodeDanmaku(ctx, svc, seriesID, epID)
		writeDanmakuSidecars(dst, 0, entries, opts.DanmakuFormat, true)
	}
}

const (
	hgDanmakuSidecarMaxPages = 20
	hgDanmakuSidecarMaxItems = 5000
)

// hgFetchEpisodeDanmaku paginates Hongguo episode danmaku safely with bounded
// page/item caps and cycle detection so malformed cursors cannot spin forever.
func hgFetchEpisodeDanmaku(ctx context.Context, svc hg.Service, seriesID, epID string) []danmakuXMLEntry {
	if svc == nil || epID == "" {
		return nil
	}
	var (
		out     []danmakuXMLEntry
		seen    = map[string]struct{}{}
		startMs int64
		cursor  string
	)
	for range hgDanmakuSidecarMaxPages {
		if ctx.Err() != nil || len(out) >= hgDanmakuSidecarMaxItems {
			break
		}
		rctx, rcancel := context.WithTimeout(ctx, hgRequestTimeout)
		page, err := svc.ListDanmaku(rctx, seriesID, epID, startMs, cursor)
		rcancel()
		if err != nil {
			log.Printf("hongguo: danmaku sidecar %s: %v", epID, err)
			break
		}
		added := 0
		var maxAt time.Duration
		for _, dm := range page.Items {
			if len(out) >= hgDanmakuSidecarMaxItems {
				break
			}
			text := strings.TrimSpace(dm.Text)
			if text == "" {
				continue
			}
			key := dm.ID
			if key == "" {
				key = fmt.Sprintf("%d:%s", dm.At.Milliseconds(), text)
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			var ctime int64
			if !dm.CreatedAt.IsZero() {
				ctime = dm.CreatedAt.Unix()
			}
			out = append(out, danmakuXMLEntry{
				At:    dm.At,
				Mode:  1,
				Color: 0xFFFFFF,
				CTime: ctime,
				ID:    dm.ID,
				Text:  text,
			})
			added++
			if dm.At > maxAt {
				maxAt = dm.At
			}
		}
		if !page.HasMore || added == 0 {
			break
		}
		nextCursor := strings.TrimSpace(page.Cursor)
		nextStart := maxAt.Milliseconds() + 1
		if nextCursor != "" && nextCursor != cursor {
			cursor = nextCursor
		} else if nextStart > startMs {
			startMs = nextStart
			cursor = ""
		} else {
			break
		}
	}
	return out
}
